package runner

import "context"

// AcquireSlot waits until one more installer may run, and returns the function that
// releases the slot.
func (r Runner) AcquireSlot(ctx context.Context) (func(), error) {
	if r.Slots == nil {
		return func() {}, nil
	}
	select {
	case r.Slots <- struct{}{}:
		return func() { <-r.Slots }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
