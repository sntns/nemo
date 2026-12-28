package engine

import (
	"context"
	"fmt"
	"os"

	"github.com/sntns/nemo/next/internal/store"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/records"
)

// lockStack takes the lock of the records of a stack, and returns its ID. The caller
// defers unlockStack.
func (e *Engine) lockStack(ctx context.Context, recordsStore *store.StackRecordsStore, operation string) (string, error) {
	lockInfo := records.LockInfo{
		ID:        e.newRunID(),
		Operation: operation,
		Who:       e.user,
		PID:       os.Getpid(),
		Version:   e.version,
		Created:   e.now(),
	}
	return recordsStore.Lock(ctx, lockInfo, e.lockTimeout)
}

// unlockStack releases the lock, even if ctx is canceled, and returns the error of
// the command. A lock that is not released prevents the next command. So it is an
// error of this command, or a warning if this command already has an error.
func (e *Engine) unlockStack(ctx context.Context, recordsStore *store.StackRecordsStore, events event.Sink, lockID string, commandError error) error {
	unlockError := recordsStore.Unlock(context.WithoutCancel(ctx), lockID)
	if unlockError == nil {
		return commandError
	}
	if commandError == nil {
		return fmt.Errorf("releasing the lock of the stack: %w", unlockError)
	}
	events.Emit(event.Event{
		Kind: event.Warning,
		Text: "could not release the lock of the stack: " + unlockError.Error(),
	})
	return commandError
}
