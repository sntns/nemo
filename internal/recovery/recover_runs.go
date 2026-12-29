package recovery

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/sntns/nemo/internal/load"
	"github.com/sntns/nemo/internal/planner"
	"github.com/sntns/nemo/pkg/driver"
	"github.com/sntns/nemo/pkg/errdefs"
	"github.com/sntns/nemo/pkg/event"
)

// readOnlyRunRetention is how long the run object of an action that modifies nothing
// is left to the command that reads its answer. After that, the command was killed.
const readOnlyRunRetention = time.Hour

// RecoverRuns records how each run on this target ended, whoever started it, from the
// oldest to the newest. Then it records the pending runs that have no run object
// on the target.
//
// If the result of a run cannot be read, RecoverRuns stops with an error. The runs of
// another target are left to a command on that target.
func (r Recoverer) RecoverRuns(ctx context.Context, manifestBundles load.ManifestBundles) (RecoveredRuns, error) {
	runObjects, err := r.Runner.ListRunObjects(ctx, r.Manifest.Name, r.TargetID)
	if err != nil {
		return RecoveredRuns{}, err
	}
	recordedRunIDs := r.Recorder.ListRecordedRuns(runObjects)

	recoveredRuns := RecoveredRuns{PreviousRunIDs: map[string]string{}}
	// These installations have a run that still runs, or whose end is recorded below: their
	// pending run is not missing.
	installationsWithFoundRun := map[string]bool{}
	// These run objects are of installations that neither the manifest nor the records
	// have.
	unknownRunObjects := map[string][]driver.RunObject{}

	for _, runObject := range runObjects {
		installationName := runObject.Installation

		// The installer still runs
		if runObject.State == driver.StateRunning && !runObject.Modifies {
			continue
		}
		if runObject.State == driver.StateRunning {
			installationsWithFoundRun[installationName] = true
			recoveredRuns.RunningInstallers = append(recoveredRuns.RunningInstallers, planner.RunningInstaller{
				Installation: installationName,
				ID:           runObject.RunID,
				Name:         runObject.Name,
				Action:       runObject.Action,
				StartedAt:    runObject.CreatedAt.Format("2006-01-02 15:04"),
				StopCommand:  runObject.StopCommand,
			})
			continue
		}

		// The run modified nothing: there is nothing to record
		if !runObject.Modifies {
			now := r.Now()
			if now.Sub(runObject.CreatedAt) > readOnlyRunRetention && now.Sub(runObject.EndedAt) > readOnlyRunRetention {
				recoveredRuns.RemovableRunObjects = append(recoveredRuns.RemovableRunObjects, runObject.RunReference)
			}
			continue
		}

		// The end of the run is recorded already
		if recordedRunIDs[runObject.RunID] {
			recoveredRuns.RemovableRunObjects = append(recoveredRuns.RemovableRunObjects, runObject.RunReference)
			continue
		}

		// Find what ran
		endedRun, err := r.findRunToRecord(ctx, manifestBundles, runObject)
		if err != nil {
			return RecoveredRuns{}, err
		}
		if endedRun == nil {
			unknownRunObjects[installationName] = append(unknownRunObjects[installationName], runObject)
			continue
		}
		pendingRun := endedRun.pendingRun
		resultBundle := endedRun.resultBundle

		// Mask its secrets. ReadAndMaskRunSecrets registers them on the event bus,
		// which masks them in the result read below. The logins and the access that
		// it returns are for a run to start.
		installation := load.Installation{
			ManifestInstallation: r.InputResolver.CallerInputs.MergeIntoInstallation(r.Manifest, installationName),
			Bundle:               load.RenderedBundle{Bundle: resultBundle},
			Dependencies:         pendingRun.Dependencies,
		}
		resolvedInputs, inputsError := r.InputResolver.ResolveInputs(r.Recorder.StackRecords(), installation, runObject.Action)
		_, _, secretsError := r.OperationBuilder.ReadAndMaskRunSecrets(runObject.RunID, resolvedInputs, resultBundle, installationName, runObject.Action)
		unreadSecretsError := errors.Join(inputsError, secretsError)
		if unreadSecretsError != nil {
			r.Events.Emit(event.Event{
				Kind:  event.Warning,
				RunID: runObject.RunID,
				Text:  fmt.Sprintf("some secrets of this run cannot be read, so they are not masked in the output of the installer: %v", unreadSecretsError),
			})
		}

		// Read its result
		installerResult, err := r.Runner.ReadResult(ctx, runObject.RunReference, resultBundle.ListOutputPaths(runObject.Action), resultBundle.IsBuiltByNemo())
		if errdefs.IsNotFound(err) {
			// The run object was removed after the list. If the records have this run as
			// pending, recordMissingRuns records that its result is lost. Under the lock,
			// that is true: no other command can have recorded it. A plan takes no lock, so
			// it reads the records again.
			continue
		}
		if err != nil {
			return RecoveredRuns{}, fmt.Errorf("%s: run %s ended while nemo was not running, and its result cannot be read (the installer stays on the target): %w", installationName, runObject.RunID, err)
		}
		runResult := installerResult.ToRunResult()
		runResult.EndedAt = runObject.EndedAt

		// Record its end. The records need the content of the bundle that they name: if
		// another one read the result, they have it already.
		var recordedBundleJSON []byte
		if resultBundle.Digest == pendingRun.Bundle.Digest {
			recordedBundleJSON = resultBundle.JSON
		}
		recordedRun, err := r.Recorder.RecordRecoveredRun(ctx, installationName, pendingRun, recordedBundleJSON, runResult)
		if err != nil {
			return RecoveredRuns{}, err
		}
		installationsWithFoundRun[installationName] = true

		// Remove its run object, unless it is the only copy of its end
		if runResult.NeverStarted || !r.Recorder.MustKeepRunObjects() {
			recoveredRuns.RemovableRunObjects = append(recoveredRuns.RemovableRunObjects, runObject.RunReference)
		} else {
			recoveredRuns.PreviousRunIDs[installationName] = runObject.RunID
		}

		// Write a note about its end
		note := errdefs.Diagnostic{
			Severity: errdefs.SeverityInfo,
			Subject:  installationName,
		}
		switch {
		case runResult.NeverStarted:
			note.Summary = fmt.Sprintf("the last %s did not start its installer, so nothing changed (run %s)", recordedRun.Action, recordedRun.ID)
		case recordedRun.Status != runResult.Status && len(runResult.LostOutputs) == 0:
			// RecordRecoveredRun records a run that succeeded as failed if the records do not
			// have its inputs.
			note.Summary = fmt.Sprintf("the last %s succeeded while nemo was not running, but is recorded as failed because its parameters and credentials are not in the records: the next up runs the installer again (run %s)", recordedRun.Action, recordedRun.ID)
		case recordedRun.Status != runResult.Status:
			note.Summary = fmt.Sprintf("the last %s succeeded while nemo was not running, but is recorded as failed: %s (run %s)", recordedRun.Action, recordedRun.Message, recordedRun.ID)
		case recordedRun.Message != runResult.Message:
			note.Summary = fmt.Sprintf("the last %s ended while nemo was not running, with status %s: %s (run %s)", recordedRun.Action, recordedRun.Status, recordedRun.Message, recordedRun.ID)
		default:
			note.Summary = fmt.Sprintf("the last %s ended while nemo was not running, with status %s, which is now recorded (run %s)", recordedRun.Action, recordedRun.Status, recordedRun.ID)
		}
		recoveredRuns.Notes = append(recoveredRuns.Notes, note)
	}

	// Installations that neither the manifest nor the records have
	removableRunObjects, warnings, err := r.checkUnknownInstallations(ctx, unknownRunObjects)
	if err != nil {
		return RecoveredRuns{}, err
	}
	recoveredRuns.RemovableRunObjects = append(recoveredRuns.RemovableRunObjects, removableRunObjects...)
	recoveredRuns.Warnings = warnings
	for _, warning := range warnings {
		recoveredRuns.UnknownInstallations = append(recoveredRuns.UnknownInstallations, warning.Subject)
	}

	// Pending runs that have no run object on this target
	missingRunNotes, err := r.recordMissingRuns(ctx, installationsWithFoundRun)
	if err != nil {
		return RecoveredRuns{}, err
	}
	recoveredRuns.Notes = append(recoveredRuns.Notes, missingRunNotes...)
	return recoveredRuns, nil
}
