package runner

import (
	"context"
	"fmt"

	"github.com/sntns/nemo/next/internal/store"
	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/records"
)

// RunAndRecord runs an installer and records its run. nemo may be killed at any
// moment, so the order matters: the run is recorded before the installer starts,
// then once the target has the installer, then when it ended. Only then is the run
// object removed, because nothing else says how the run ended. It stays if
// the recorder has to keep it (MustKeepRunObjects).
func (r Runner) RunAndRecord(ctx context.Context, recorder *store.Recorder, operation driver.Operation, pendingRun records.PendingRun, bundle []byte, isBuiltByNemo bool) (Result, records.Run, error) {
	err := recorder.RecordRunStart(ctx, operation.Installation, pendingRun, bundle)
	if err != nil {
		return Result{}, records.Run{}, err
	}

	// From here an installer may run: what it does is recorded even if ctx is
	// canceled.
	recordInstallerStarted := func() {
		err := recorder.RecordInstallerStarted(context.WithoutCancel(ctx), operation.Installation)
		if err != nil {
			r.Events.Emit(event.Event{
				Kind:  event.Warning,
				RunID: operation.RunID,
				Text:  "could not record that the installer started: " + err.Error(),
			})
		}
	}
	result, err := r.Run(ctx, operation, isBuiltByNemo, recordInstallerStarted)
	if err != nil {
		return Result{}, records.Run{}, fmt.Errorf("could not read how the %s ended, and the installer may still be running. The next command will read the result: %w", operation.Action, err)
	}
	recordedRun, err := recorder.RecordRunEnd(context.WithoutCancel(ctx), operation.Installation, result.ToRunResult())
	if err != nil {
		return Result{}, records.Run{}, fmt.Errorf("could not record the result of the %s. The next command will read the result again: %w", operation.Action, err)
	}

	if !recorder.MustKeepRunObjects() || result.NeverStarted {
		r.RemoveRunObject(ctx, operation.RunReference)
	}
	return result, recordedRun, nil
}
