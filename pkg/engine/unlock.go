package engine

import "context"

// Unlock removes the lock that has this ID. It is for the lock of a nemo that was killed.
func (e *Engine) Unlock(ctx context.Context, stack Stack, lockID string) (err error) {
	defer sanitizeError(&err)
	openedStore, _, err := e.openRecords(stack)
	if err != nil {
		return err
	}
	return openedStore.Unlock(ctx, lockID)
}
