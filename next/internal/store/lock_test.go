package store_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/sntns/nemo/next/internal/store"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/records"
	"github.com/sntns/nemo/next/pkg/records/memory"
)

func newLockInfo(lockID string) records.LockInfo {
	return records.LockInfo{ID: lockID, Operation: "up", Who: "ana@mac"}
}

func TestLockWaitsForUnlock(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// Given a lock that is unlocked after 26 seconds
		recordsStore := memory.New(nil)
		if _, err := newStore(recordsStore).Lock(t.Context(), newLockInfo("a"), 0); err != nil {
			t.Fatal(err)
		}
		var unlockedAt time.Time
		go func() {
			time.Sleep(26 * time.Second)
			unlockedAt = time.Now()
			if err := newStore(recordsStore).Unlock(t.Context(), "a"); err != nil {
				t.Error(err)
			}
		}()

		// When another command waits for it
		var events event.Recorder
		if _, err := store.NewStackRecordsStore(recordsStore, "shop", "", &events).Lock(t.Context(), newLockInfo("b"), 10*time.Minute); err != nil {
			t.Fatal(err)
		}

		// Then it takes the lock soon after, and says once that it waits
		if delay := time.Since(unlockedAt); delay > 3*time.Second {
			t.Errorf("expected the lock less than 3s after the unlock, got %s", delay)
		}
		waitEvents := events.Events()
		if len(waitEvents) != 2 {
			t.Fatalf("expected the start and the end of one step, got %+v", waitEvents)
		}
		if !strings.Contains(waitEvents[0].Text, "ana@mac") {
			t.Errorf("expected the holder of the lock in the event, got %q", waitEvents[0].Text)
		}
		if waitEvents[1].Status != event.Done {
			t.Errorf("expected the step done, got %s", waitEvents[1].Status)
		}
	})
}

func TestLockTimeout(t *testing.T) {
	for _, timeout := range []time.Duration{0, time.Minute} {
		t.Run(timeout.String(), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				recordsStore := memory.New(nil)
				if _, err := newStore(recordsStore).Lock(t.Context(), newLockInfo("a"), 0); err != nil {
					t.Fatal(err)
				}

				startedAt := time.Now()
				_, err := newStore(recordsStore).Lock(t.Context(), newLockInfo("b"), timeout)

				if !errors.Is(err, errdefs.ErrLocked) || !strings.Contains(err.Error(), "stack shop is locked by nemo up, run by ana@mac") {
					t.Errorf("expected an ErrLocked with the holder, got %v", err)
				}
				if waited := time.Since(startedAt); waited != timeout {
					t.Errorf("expected to wait %s, got %s", timeout, waited)
				}
			})
		})
	}
}

func TestLockInterrupted(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		recordsStore := memory.New(nil)
		if _, err := newStore(recordsStore).Lock(t.Context(), newLockInfo("a"), 0); err != nil {
			t.Fatal(err)
		}

		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		_, err := newStore(recordsStore).Lock(ctx, newLockInfo("b"), time.Minute)

		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("expected the error of the context, got %v", err)
		}
	})
}
