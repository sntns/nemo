package engine

import (
	"cmp"
	"context"
	"fmt"

	"github.com/sntns/nemo/next/internal/store"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/event"
)

// CopyRecordsOptions are the options of CopyRecords.
type CopyRecordsOptions struct {
	// Events receives the events of this call. If it is nil, they go to the sink of the
	// engine.
	Events event.Sink
	// Operation is the nemo command that copies the records, such as stack import. Another
	// command that waits for the lock shows it. If it is empty, it is up.
	Operation string
	// RemoveSource removes the records from the first place, so that nobody uses them by
	// mistake.
	RemoveSource bool
}

// CopyRecords copies the records of a stack to another place, with the lock of both
// places. If sourceStack has a TargetID, it copies only the records of this target. The
// first place keeps the records, unless RemoveSource is true.
func (e *Engine) CopyRecords(ctx context.Context, sourceStack, destinationStack Stack, options CopyRecordsOptions) (err error) {
	defer sanitizeError(&err)
	stackName := sourceStack.name()
	if stackName != destinationStack.name() {
		return errdefs.Errorf(errdefs.ErrInvalid, "the records of stack %s cannot be copied to stack %s: the names must be the same", stackName, destinationStack.name())
	}
	openedSourceStore, _, err := e.openRecords(sourceStack)
	if err != nil {
		return err
	}
	openedDestinationStore, _, err := e.openRecords(destinationStack)
	if err != nil {
		return err
	}
	events := e.newBus(options.Events, stackName, "move")
	sourceStore := e.newRecordsStore(openedSourceStore, stackName, events)
	destinationStore := e.newRecordsStore(openedDestinationStore, stackName, events)

	hasRecordsToCopy, err := store.HasRecordsToCopy(ctx, sourceStore, destinationStore, sourceStack.TargetID)
	if err != nil {
		return err
	}
	if !hasRecordsToCopy && !options.RemoveSource {
		return nil
	}

	endCommandStep := event.StartStep(events, event.Event{Action: event.ActionMove})
	defer func() { endCommandStep(err) }()
	operation := cmp.Or(options.Operation, "up")
	sourceLockID, err := e.lockStack(ctx, sourceStore, operation)
	if err != nil {
		return err
	}
	defer func() { err = e.unlockStack(ctx, sourceStore, events, sourceLockID, err) }()
	destinationLockID, err := e.lockStack(ctx, destinationStore, operation)
	if err != nil {
		return err
	}
	defer func() { err = e.unlockStack(ctx, destinationStore, events, destinationLockID, err) }()

	moveStep := event.Event{
		Action:   event.ActionMove,
		Resource: "records",
		Text:     fmt.Sprintf("from %s to %s", sourceStore.Describe(), destinationStore.Describe()),
	}
	return event.RunStep(events, moveStep, func() error {
		if err := store.CopyRecords(ctx, sourceStore, destinationStore, sourceStack.TargetID); err != nil {
			return err
		}
		if !options.RemoveSource {
			return nil
		}
		return store.RemoveCopiedRecords(ctx, sourceStore, sourceStack.TargetID)
	})
}
