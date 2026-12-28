package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/manifest"
	"github.com/sntns/nemo/next/pkg/records"
)

const (
	minLockRetryDelay = 100 * time.Millisecond
	maxLockRetryDelay = 3 * time.Second
)

// Lock takes the lock of the manifest of a stack, even if the stack is not saved yet, and
// returns the function that releases it. If another nemo holds it, Lock retries until the
// timeout, then returns a *records.LockError. The kernel releases the lock of a nemo that
// is killed.
//
// A command that changes the manifest, or that changes the target from it, holds this lock
// from before it reads the manifest until its end. It takes the lock of the records after
// this one, never before: two commands would wait for each other.
func (s *Store) Lock(ctx context.Context, stackName string, info records.LockInfo, timeout time.Duration, events event.Sink) (unlock func(), err error) {
	if err := manifest.ValidateStackName(stackName); err != nil {
		return nil, err
	}
	unlock, err = s.tryLock(stackName, info)
	var lockError *records.LockError
	if !errors.As(err, &lockError) {
		return unlock, err
	}
	if timeout <= 0 {
		return nil, err
	}

	waitStep := event.Event{
		Action:   event.ActionWait,
		Resource: "lock:" + stackName,
		Text:     fmt.Sprintf("the stack is locked by %s, timeout %s", lockError.DescribeHolder(), timeout),
	}
	err = event.RunStep(events, waitStep, func() error {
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

			unlock, err = s.tryLock(stackName, info)
			if !errors.As(err, &lockError) {
				return err
			}
			retryDelay = min(2*retryDelay, maxLockRetryDelay)
		}
	})
	if err != nil {
		return nil, err
	}
	return unlock, nil
}

// tryLock takes the lock, or returns a *records.LockError if another nemo holds it.
func (s *Store) tryLock(stackName string, info records.LockInfo) (unlock func(), err error) {
	lockContent, err := json.Marshal(info)
	if err != nil {
		return nil, err
	}
	lockPath := s.manifestPath(stackName) + ".lock"
	if err := os.MkdirAll(filepath.Dir(lockPath), 0o700); err != nil {
		return nil, err
	}
	lockFile, err := os.OpenFile(lockPath, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	isLocked, err := flock(lockFile)
	if err != nil {
		lockFile.Close()
		return nil, err
	}

	if !isLocked {
		lockFile.Close()
		// The other nemo takes the lock, and then writes its LockInfo in the file.
		// Between the two, the file is empty, and the error does not tell who has the
		// lock.
		otherLockContent, err := os.ReadFile(lockPath)
		if err != nil {
			return nil, &records.LockError{Stack: stackName}
		}
		var otherLockInfo records.LockInfo
		if err := json.Unmarshal(otherLockContent, &otherLockInfo); err != nil {
			return nil, &records.LockError{Stack: stackName}
		}
		return nil, &records.LockError{
			Stack: stackName,
			Info:  otherLockInfo,
		}
	}

	if err := lockFile.Truncate(0); err != nil {
		lockFile.Close()
		return nil, err
	}
	if _, err := lockFile.WriteAt(lockContent, 0); err != nil {
		lockFile.Close()
		return nil, err
	}
	return func() {
		_ = lockFile.Truncate(0) //nolint:errcheck // Close releases the lock in any case
		_ = funlock(lockFile)    //nolint:errcheck // Close releases the lock in any case
		lockFile.Close()
	}, nil
}
