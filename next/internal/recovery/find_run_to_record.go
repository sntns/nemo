package recovery

import (
	"context"
	"fmt"

	"github.com/sntns/nemo/next/internal/load"
	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/records"
)

// runToRecord is a run that ended after its nemo was killed.
type runToRecord struct {
	// pendingRun is the run as it is, or would be, in the records before its end.
	pendingRun records.PendingRun
	// resultBundle is the bundle that says which outputs the run wrote.
	resultBundle load.Bundle
}

// findRunToRecord finds what to record of the run that left a run object. It returns nil
// if neither the manifest nor the records have its installation.
//
// If the records have the run as pending, everything comes from them. If they do not, the
// run was started from another home, or by a Terraform that was killed before it saved
// the records. What it ran is then the closest that the manifest and the records have.
func (r Recoverer) findRunToRecord(ctx context.Context, manifestBundles load.ManifestBundles, runObject driver.RunObject) (*runToRecord, error) {
	installationName := runObject.Installation
	stackRecords := r.Recorder.StackRecords()
	recordedInstallation := stackRecords.Installations[installationName]

	// The records have the run
	if recordedInstallation != nil && recordedInstallation.PendingRun != nil && recordedInstallation.PendingRun.ID == runObject.RunID {
		pendingRun := *recordedInstallation.PendingRun
		pendingBundle, err := load.LoadRecordedBundle(stackRecords, pendingRun.Bundle)
		if err != nil {
			return nil, err
		}
		return &runToRecord{
			pendingRun:   pendingRun,
			resultBundle: pendingBundle,
		}, nil
	}

	// They do not. Two bundles are needed:
	//   - resultBundle, to read the outputs of the run;
	//   - installedBundle, to record: a later uninstall runs this one.

	// resultBundle is the bundle of the manifest, if the command has loaded it. Else it is
	// the recorded one. Else it is the one of the manifest again, which has to be pulled,
	// because the command does not name this installation.
	resultBundle := manifestBundles.Bundles[installationName].Bundle
	if resultBundle.JSON == nil && recordedInstallation != nil && recordedInstallation.Bundle.Digest != "" {
		recordedBundle, err := load.LoadRecordedBundle(stackRecords, recordedInstallation.Bundle)
		if err != nil {
			return nil, err
		}
		resultBundle = recordedBundle
	}
	manifestInstallation, isInManifest := r.Manifest.FindInstallation(installationName)
	if resultBundle.JSON == nil && isInManifest && manifestInstallation.External == nil {
		pulledBundle, err := r.BundleLoader.LoadBundle(ctx, manifestInstallation)
		if err != nil {
			return nil, fmt.Errorf("%s: run %s ended while nemo was not running, and its bundle cannot be read: %w", installationName, runObject.RunID, err)
		}
		resultBundle = pulledBundle
	}
	if resultBundle.JSON == nil {
		return nil, nil
	}

	// installedBundle is the bundle that the records say is installed. If none is, it is
	// resultBundle.
	installedBundle := resultBundle
	installedBundleRef := resultBundle.ToRecord()
	dependencies := manifestBundles.Installations[installationName].Dependencies
	if recordedInstallation.IsPresent() {
		recordedBundle, err := load.LoadRecordedBundle(stackRecords, recordedInstallation.Bundle)
		if err != nil {
			return nil, err
		}
		installedBundle = recordedBundle
		installedBundleRef = recordedInstallation.Bundle
		dependencies = recordedInstallation.Dependencies
	}
	var recordedInputs records.Inputs
	if recordedInstallation != nil {
		recordedInputs = recordedInstallation.Inputs
	}
	return &runToRecord{
		pendingRun: records.PendingRun{
			ID:                    runObject.RunID,
			Action:                runObject.Action,
			Bundle:                installedBundleRef,
			Inputs:                recordedInputs,
			Dependencies:          dependencies,
			Target:                r.TargetID,
			Created:               runObject.CreatedAt,
			InstallerStarted:      true,
			LeavesNothingOnTarget: r.IsDockerTarget && !installedBundle.MustAccessTarget(),
		},
		resultBundle: resultBundle,
	}, nil
}
