package recovery

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/sntns/nemo/next/internal/load"
	"github.com/sntns/nemo/next/internal/store"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/records"
)

// recordMissingRuns records the pending runs that have no run object on this target. The
// result of such a run is lost if the target had its installer. If not, the run never
// started.
//
// installationsWithFoundRun have a run that still runs, or whose end was just
// recorded: their pending run is not missing.
func (r Recoverer) recordMissingRuns(ctx context.Context, installationsWithFoundRun map[string]bool) (errdefs.Diagnostics, error) {
	var notes errdefs.Diagnostics
	stackRecords := r.Recorder.StackRecords()
	for _, installationName := range slices.Sorted(maps.Keys(stackRecords.Installations)) {
		pendingRun := stackRecords.Installations[installationName].PendingRun
		if pendingRun == nil || installationsWithFoundRun[installationName] {
			continue
		}
		isOnOtherTarget := !pendingRun.Target.IsZero() && pendingRun.Target != r.TargetID
		if isOnOtherTarget {
			continue
		}

		if !pendingRun.InstallerStarted {
			result := store.RunResult{
				Status:       records.Failed,
				Message:      "the installer never started",
				NeverStarted: true,
			}
			_, err := r.Recorder.RecordRecoveredRun(ctx, installationName, *pendingRun, nil, result)
			if err != nil {
				return nil, err
			}
			notes = append(notes, errdefs.Diagnostic{
				Severity: errdefs.SeverityInfo,
				Subject:  installationName,
				Summary:  fmt.Sprintf("the last %s did not start its installer, so nothing changed (run %s)", pendingRun.Action, pendingRun.ID),
			})
			continue
		}

		bundle, err := load.LoadRecordedBundle(stackRecords, pendingRun.Bundle)
		if err != nil {
			return nil, err
		}
		result := store.RunResult{
			Status:      records.Failed,
			Message:     "the result is lost, because the installer is no longer on the target",
			LostOutputs: slices.Sorted(maps.Keys(bundle.ListOutputPaths(pendingRun.Action))),
		}
		recordedRun, err := r.Recorder.RecordRecoveredRun(ctx, installationName, *pendingRun, bundle.JSON, result)
		if err != nil {
			return nil, err
		}
		notes = append(notes, errdefs.Diagnostic{
			Severity: errdefs.SeverityInfo,
			Subject:  installationName,
			Summary:  fmt.Sprintf("the last %s is recorded as failed: %s (run %s)", recordedRun.Action, recordedRun.Message, recordedRun.ID),
		})
	}
	return notes, nil
}
