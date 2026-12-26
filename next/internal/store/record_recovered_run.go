package store

import (
	"context"
	"encoding/json"

	"github.com/sntns/nemo/next/pkg/records"
)

// RecordRecoveredRun records the end of a run that ended after its nemo was killed, and
// returns the run as it is recorded.
//
// The records may not have this run: another home started it, or Terraform was
// killed before it saved its state. It is still the last run that changed the
// target, so it becomes the last run of its installation. The records do not have
// the inputs that it was given, so if it succeeded it is recorded as failed, and
// the next up runs it again.
func (r *Recorder) RecordRecoveredRun(ctx context.Context, installationName string, pendingRun records.PendingRun, bundle []byte, result RunResult) (records.Run, error) {
	var run records.Run
	err := r.Update(ctx, func(stackRecords *records.StackRecords) {
		recordedInstallation := stackRecords.Installations[installationName]
		if recordedInstallation == nil {
			recordedInstallation = &records.Installation{}
			stackRecords.Installations[installationName] = recordedInstallation
		}

		isStartRecorded := recordedInstallation.PendingRun != nil && recordedInstallation.PendingRun.ID == pendingRun.ID
		if isStartRecorded {
			pendingRun = *recordedInstallation.PendingRun
		} else {
			if recordedInstallation.PendingRun != nil {
				replacedRun := recordedInstallation.PendingRun.ToRun(records.Failed)
				replacedRun.Message = "the result of this run was never read, because another run replaced it"
				replacedRun.Ended = r.now()
				r.appendRun(recordedInstallation, replacedRun)
			}
			if bundle != nil {
				if stackRecords.Bundles == nil {
					stackRecords.Bundles = map[string]json.RawMessage{}
				}
				stackRecords.Bundles[pendingRun.Bundle.Digest] = bundle
			}
		}
		recordedInstallation.PendingRun = nil

		run = pendingRun.ToRun(result.Status)
		run.Message = result.Message
		run.Ended = result.EndedAt
		if run.Ended.IsZero() {
			run.Ended = r.now()
		}
		hasUnknownInputs := !isStartRecorded && records.IsInstallOrUpgrade(run.Action) && result.Status == records.Succeeded
		if hasUnknownInputs {
			run.Status = records.Failed
			run.Message = "the run succeeded, but its parameters and credentials are not in the records: the next up runs it again"
		}
		if len(result.LostOutputs) > 0 && !result.NeverStarted {
			failRunWithLostOutputs(&run, result.LostOutputs)
		}
		r.appendRun(recordedInstallation, run)
		if result.NeverStarted {
			return
		}

		if records.IsBuiltInAction(run.Action) {
			recordedInstallation.LastAppliedRun = run
			if pendingRun.LeavesNothingOnTarget {
				recordedInstallation.LastAppliedRun.Target = records.TargetID{}
			}
			recordedInstallation.Bundle = pendingRun.Bundle
		}
		// An uninstall keeps the inputs and the dependencies: it needs them if it has
		// to run again, and the volumes that remain were created with these secrets.
		if records.IsInstallOrUpgrade(run.Action) {
			recordedInstallation.PreviousImages = nil
			recordedInstallation.Inputs = pendingRun.Inputs
			recordedInstallation.Dependencies = pendingRun.Dependencies
		}
		// If the inputs are unknown, the installer succeeded: the bundle is installed,
		// although the run is recorded as failed.
		if records.IsInstallOrUpgrade(run.Action) && (run.Status == records.Succeeded || hasUnknownInputs) {
			recordedInstallation.Installed = true
		}
		// An upgrade that the records do not have, even a failed one, shows that the
		// installation was installed.
		if !isStartRecorded && run.Action == records.ActionUpgrade {
			recordedInstallation.Installed = true
		}
		if run.Action == records.ActionUninstall && run.Status == records.Succeeded {
			recordedInstallation.Installed = false
		}
		recordOutputs(recordedInstallation, run, result, stackRecords.Bundles[run.Digest])
	})
	return run, err
}
