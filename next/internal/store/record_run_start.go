package store

import (
	"context"
	"encoding/json"

	"github.com/sntns/nemo/next/pkg/records"
)

// RecordRunStart records a run before its installer starts. If this nemo is
// killed, another one finds there what it needs to record how the run ended.
func (r *Recorder) RecordRunStart(ctx context.Context, installationName string, pendingRun records.PendingRun, bundle []byte) error {
	pendingRun.Created = r.now()
	return r.Update(ctx, func(stackRecords *records.StackRecords) {
		recordedInstallation := stackRecords.Installations[installationName]
		if recordedInstallation == nil {
			recordedInstallation = &records.Installation{}
			stackRecords.Installations[installationName] = recordedInstallation
		}
		if recordedInstallation.PendingRun != nil {
			replacedRun := recordedInstallation.PendingRun.ToRun(records.Failed)
			replacedRun.Message = "the result of this run was never read, because another run replaced it"
			replacedRun.Ended = r.now()
			r.appendRun(recordedInstallation, replacedRun)
		}
		recordedInstallation.PendingRun = &pendingRun
		if bundle != nil {
			if stackRecords.Bundles == nil {
				stackRecords.Bundles = map[string]json.RawMessage{}
			}
			stackRecords.Bundles[pendingRun.Bundle.Digest] = bundle
		}
	})
}
