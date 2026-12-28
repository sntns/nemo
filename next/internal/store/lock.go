package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/records"
)

const (
	minLockRetryDelay = 100 * time.Millisecond
	maxLockRetryDelay = 3 * time.Second
)

// Lock takes the lock of the records and returns its ID. If another nemo holds it,
// Lock retries until the timeout, then returns the *records.LockError.
func (s *StackRecordsStore) Lock(ctx context.Context, info records.LockInfo, timeout time.Duration) (string, error) {
	lockID, err := s.store.Lock(ctx, info)
	var lockError *records.LockError
	if !errors.As(err, &lockError) {
		return lockID, err
	}
	lockError.Stack = s.stackName
	lockError.Location = s.Describe()
	if timeout <= 0 {
		return "", err
	}

	waitStep := event.Event{
		Action:   event.ActionWait,
		Resource: "lock:" + s.stackName,
		Text:     fmt.Sprintf("the stack is locked by %s, timeout %s", lockError.DescribeHolder(), timeout),
	}
	err = event.RunStep(s.events, waitStep, func() error {
		timedOut := time.After(timeout)
		retryDelay := minLockRetryDelay
		for {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-timedOut:
				return err
			case <-time.After(retryDelay):
			}

			lockID, err = s.store.Lock(ctx, info)
			if !errors.As(err, &lockError) {
				return err
			}
			lockError.Stack = s.stackName
			lockError.Location = s.Describe()
			retryDelay = min(2*retryDelay, maxLockRetryDelay)
		}
	})
	if err != nil {
		return "", err
	}
	return lockID, nil
}

// Unlock removes the lock that has this ID.
func (s *StackRecordsStore) Unlock(ctx context.Context, lockID string) error {
	return s.store.Unlock(ctx, lockID)
}
