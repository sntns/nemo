package engine

import (
	"context"

	"github.com/sntns/nemo/next/internal/store"
	"github.com/sntns/nemo/next/pkg/errdefs"
)

// HasRecordsToCopy returns true if CopyRecords has something to copy. If the other
// place has the records of another stack, the error is errdefs.ErrAlreadyExists.
func (e *Engine) HasRecordsToCopy(ctx context.Context, sourceStack, destinationStack Stack) (_ bool, err error) {
	defer sanitizeError(&err)
	stackName := sourceStack.name()
	if stackName != destinationStack.name() {
		return false, errdefs.Errorf(errdefs.ErrInvalid, "the records of stack %s cannot be copied to stack %s: the names must be the same", stackName, destinationStack.name())
	}
	openedSourceStore, _, err := e.openRecords(sourceStack)
	if err != nil {
		return false, err
	}
	openedDestinationStore, _, err := e.openRecords(destinationStack)
	if err != nil {
		return false, err
	}
	sourceStore := e.newRecordsStore(openedSourceStore, stackName, nil)
	destinationStore := e.newRecordsStore(openedDestinationStore, stackName, nil)
	return store.HasRecordsToCopy(ctx, sourceStore, destinationStore, sourceStack.TargetID)
}
