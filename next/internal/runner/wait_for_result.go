package runner

import (
	"context"
	"io"

	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/records"
)

// waitForResult waits until the installer ends, and copies what it prints to output
// meanwhile. If the log cannot be read, that is a warning: the exit code and the
// outputs are what matters.
func (r Runner) waitForResult(ctx context.Context, runReference driver.RunReference, outputPaths map[string]string, output *installerOutput) (Result, error) {
	logsCtx, cancelLogs := context.WithCancel(ctx)
	defer cancelLogs()
	logsFinished := make(chan error, 1)
	go func() {
		logsFinished <- r.copyLogs(logsCtx, runReference, output)
	}()

	exit, err := r.Driver.Wait(logsCtx, runReference, outputPaths)
	if err != nil {
		// The logs may have no end.
		cancelLogs()
	}
	logsError := <-logsFinished
	output.endLine()
	if err != nil {
		return Result{}, r.cleanError(err)
	}
	if logsError != nil {
		r.Events.Emit(event.Event{
			Kind:  event.Warning,
			RunID: runReference.RunID,
			Text:  "the log of the installer is incomplete: " + logsError.Error(),
		})
	}

	result := Result{
		Exit:      exit,
		Status:    records.Succeeded,
		Unchanged: output.unchanged,
	}
	result.Message = r.Events.CleanText(exit.Message)
	if exit.Code != 0 {
		result.Status = records.Failed
		result.Reason = r.Events.CleanText(output.reason)
	}
	return result, nil
}

func (r Runner) copyLogs(ctx context.Context, runReference driver.RunReference, output *installerOutput) error {
	logs, err := r.Driver.Logs(ctx, runReference)
	if err != nil {
		return err
	}
	defer logs.Close()
	_, err = io.Copy(output, logs)
	return err
}
