package apply

import (
	"context"

	"github.com/sntns/nemo/next/pkg/event"
)

// removeRecordedRunObjects removes the run objects whose end is recorded, if nothing of the
// stack is installed any more.
//
// Terraform saves the records only when the command ends, so the run objects were kept. If
// nothing of the stack is installed any more, no later command will remove them, and they
// would keep the images of the bundles in use: they are removed now.
//
// The nodes that remove images run in parallel, and each calls it first. The first call
// removes the run objects, and the others wait until it has.
func (e *planExecution) removeRecordedRunObjects(ctx context.Context) {
	e.removeRunObjectsOnce.Do(func() {
		if !e.Recorder.MustKeepRunObjects() {
			return
		}
		for _, installation := range e.Recorder.StackRecords().Installations {
			if installation.IsPresent() || installation.PendingRun != nil {
				return
			}
		}

		runObjects, err := e.Runner.ListRunObjects(context.WithoutCancel(ctx), e.plan.Stack, e.TargetID)
		if err != nil {
			e.Events.Emit(event.Event{
				Kind: event.Warning,
				Text: "could not remove the ended installers from the target: " + err.Error(),
			})
			// ListRunObjects may have returned a part of the run objects: this part is
			// removed.
		}
		recordedRunIDs := e.Recorder.ListRecordedRuns(runObjects)
		for _, runObject := range runObjects {
			if recordedRunIDs[runObject.RunID] {
				e.Runner.RemoveRunObject(ctx, runObject.RunReference)
			}
		}
	})
}
