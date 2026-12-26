package store

import (
	"context"

	"github.com/sntns/nemo/next/pkg/records"
)

// RecordInstallerStarted records that the target has the installer of the pending
// run. If the installer is not found later, the run is lost; without this, the
// run is known to have never started.
func (r *Recorder) RecordInstallerStarted(ctx context.Context, installationName string) error {
	return r.Update(ctx, func(stackRecords *records.StackRecords) {
		stackRecords.Installations[installationName].PendingRun.InstallerStarted = true
	})
}
