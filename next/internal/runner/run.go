package runner

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/records"
)

var errDeadlineExceeded = errors.New("deadline exceeded")

// Run runs an installer until it ends. If ctx is canceled, or if the deadline of the
// operation passes, Run stops the installer and still reads its outputs.
//
// If Run returns an error, nobody knows how the installer ended, and it may still
// run. The run object always stays, except when the installer could not start: the
// caller removes it with RemoveRunObject.
//
// isBuiltByNemo is true if the installer prints the progress lines of nemo's contract.
// onInstallerStarted, if it is not nil, is called once the target has the installer.
func (r Runner) Run(ctx context.Context, operation driver.Operation, isBuiltByNemo bool, onInstallerStarted func()) (Result, error) {
	// There are three contexts:
	//   - ctx is that of the command;
	//   - installerCtx ends with ctx, or at the deadline: the installer is then stopped;
	//   - waitCtx does not end with them, because an installer that is stopped still
	//     prints lines and writes outputs. It ends only if the installer cannot be
	//     stopped.
	installerCtx := ctx
	if operation.Deadline > 0 {
		deadlineCtx, cancelDeadline := context.WithTimeoutCause(ctx, operation.Deadline, errDeadlineExceeded)
		defer cancelDeadline()
		installerCtx = deadlineCtx
	}
	waitCtx, cancelWait := context.WithCancel(context.WithoutCancel(ctx))
	defer cancelWait()

	// Start the installer
	startError := r.Driver.Start(installerCtx, operation)
	if startError != nil {
		// The installer may run as long as the run object is there: it is removed even
		// if ctx is canceled.
		removeError := r.Driver.Remove(context.WithoutCancel(ctx), operation.RunReference)
		if removeError != nil {
			return Result{}, r.cleanError(errors.Join(startError, removeError))
		}
		neverStartedResult := Result{
			Exit: driver.Exit{
				Code:         -1,
				Message:      r.Events.CleanText("the installer could not start: " + startError.Error()),
				NeverStarted: true,
			},
			Status: records.Failed,
		}
		if ctx.Err() != nil {
			neverStartedResult.Status = records.Canceled
			neverStartedResult.Message = "canceled before the installer started"
		}
		return neverStartedResult, nil
	}
	if onInstallerStarted != nil {
		onInstallerStarted()
	}

	// Stop the installer when installerCtx ends
	stopFinished := make(chan struct{})
	isStopped := false
	var stopError error
	cancelStop := context.AfterFunc(installerCtx, func() {
		defer close(stopFinished)
		stopStep := event.Event{
			RunID:    operation.RunID,
			Action:   event.ActionStop,
			Resource: "installer",
		}
		stopError = event.RunStep(r.Events, stopStep, func() error {
			var err error
			isStopped, err = r.Driver.Stop(waitCtx, operation.RunReference)
			return err
		})
		if stopError != nil {
			// The installer may never end.
			cancelWait()
		}
	})

	// Wait until the installer ends
	output := &installerOutput{
		events:        r.Events,
		runID:         operation.RunID,
		isBuiltByNemo: isBuiltByNemo,
	}
	result, waitError := r.waitForResult(waitCtx, operation.RunReference, operation.Outputs, output)
	hasStopBegun := !cancelStop()
	if hasStopBegun {
		// isStopped and stopError are read once the stop has written them.
		<-stopFinished
	}

	// The installer ended without a result that can be read
	if waitError != nil {
		lostResult := Result{
			Exit: driver.Exit{
				Code:        -1,
				LostOutputs: slices.Sorted(maps.Keys(operation.Outputs)),
			},
			Status: records.Failed,
		}
		switch {
		case errdefs.IsNotFound(waitError):
			lostResult.Message = "the installer was removed from the target while it was running"
		case errors.Is(stopError, driver.ErrStopTimeout):
			lostResult.Message = driver.ErrStopTimeout.Error()
		case stopError != nil:
			return Result{}, r.cleanError(stopError)
		default:
			return Result{}, waitError
		}
		result = lostResult
	}

	// The target had the installer, and could not start it
	if result.NeverStarted {
		neverStartedResult := Result{
			Exit: driver.Exit{
				Code:         -1,
				Message:      r.Events.CleanText("the installer could not start: " + result.Message),
				NeverStarted: true,
			},
			Status: records.Failed,
		}
		if ctx.Err() != nil {
			neverStartedResult.Status = records.Canceled
			neverStartedResult.Message = "canceled before the installer started"
		}
		return neverStartedResult, nil
	}

	// The installer was stopped. What it printed meanwhile is not why it ended, so the
	// reason is dropped.
	hasDeadlinePassed := errors.Is(context.Cause(installerCtx), errDeadlineExceeded)
	if hasDeadlinePassed && result.Status != records.Succeeded {
		result.Status = records.Failed
		result.Reason = ""
		if result.Code >= 0 {
			result.Message = fmt.Sprintf("the installer exited with code %d", result.Code)
		}
		stopReason := fmt.Sprintf("the installer was stopped because it ran for more than %s", operation.Deadline)
		if r.DeadlineSetting != "" {
			stopReason += " (" + r.DeadlineSetting + ")"
		}
		result.Message = stopReason + ": " + result.Message
	}
	if !hasDeadlinePassed && isStopped {
		result.Status = records.Canceled
		result.Reason = ""
		if result.Code >= 0 {
			result.Message = fmt.Sprintf("the installer exited with code %d", result.Code)
		}
		result.Message = "stopped: " + result.Message
	}
	return result, nil
}
