package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/sntns/nemo/pkg/errdefs"
	"github.com/sntns/nemo/pkg/event"
	"github.com/sntns/nemo/pkg/records"
)

func newLockInfo(operation string) records.LockInfo {
	return records.LockInfo{
		ID:        "01J" + operation,
		Operation: operation,
		Who:       "ana@mac",
	}
}

func TestLockHeldByAnother(t *testing.T) {
	tests := []struct {
		name    string
		timeout time.Duration
		// releasedAfter is when the other nemo releases the lock; 0 is never.
		releasedAfter time.Duration
		canceledAfter time.Duration
		expectedError error
		expectedWait  bool
	}{
		{
			name:          "no time to wait",
			expectedError: errdefs.ErrLocked,
		},
		{
			name:          "released in time",
			timeout:       time.Minute,
			releasedAfter: 20 * time.Second,
			expectedWait:  true,
		},
		{
			name:          "never released",
			timeout:       time.Minute,
			expectedError: errdefs.ErrLocked,
			expectedWait:  true,
		},
		{
			name:          "canceled",
			timeout:       time.Minute,
			canceledAfter: time.Second,
			expectedError: context.Canceled,
			expectedWait:  true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				// Given a lock that an up holds, on a stack that is not saved
				manifestStore := New(filepath.Join(t.TempDir(), "home"))
				unlockUp, err := manifestStore.Lock(t.Context(), "shop", newLockInfo("up"), 0, event.Discard)
				if err != nil {
					t.Fatal(err)
				}
				if tc.releasedAfter > 0 {
					time.AfterFunc(tc.releasedAfter, unlockUp)
				} else {
					// Windows does not remove a file that is open.
					defer unlockUp()
				}
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				if tc.canceledAfter > 0 {
					time.AfterFunc(tc.canceledAfter, cancel)
				}

				// When a down takes it
				events := &event.Recorder{}
				unlockDown, err := manifestStore.Lock(ctx, "shop", newLockInfo("down"), tc.timeout, events)

				// Then the error, or the wait, names the up
				if !errors.Is(err, tc.expectedError) {
					t.Fatalf("expected the error %v, got %v", tc.expectedError, err)
				}
				if errors.Is(err, errdefs.ErrLocked) && !strings.HasPrefix(err.Error(), "stack shop is locked by nemo up, run by ana@mac since ") {
					t.Errorf("expected an error that names the up, got %v", err)
				}
				hasWaited := len(events.Events()) > 0
				if hasWaited != tc.expectedWait {
					t.Fatalf("expected a wait: %v, got %+v", tc.expectedWait, events.Events())
				}
				if hasWaited && !strings.HasPrefix(events.Events()[0].Text, "the stack is locked by nemo up, run by ana@mac since ") {
					t.Errorf("expected a wait that names the up, got %+v", events.Events()[0])
				}
				if err == nil {
					unlockDown()
				}
			})
		})
	}
}

func TestLockAgainAfterUnlock(t *testing.T) {
	manifestStore := New(t.TempDir())
	for _, operation := range []string{"up", "down"} {
		unlock, err := manifestStore.Lock(t.Context(), "shop", newLockInfo(operation), 0, event.Discard)
		if err != nil {
			t.Fatal(err)
		}
		unlock()
	}
	// The lock of one stack does not stop the others.
	for _, stackName := range []string{"shop", "blog"} {
		unlock, err := manifestStore.Lock(t.Context(), stackName, newLockInfo("up"), 0, event.Discard)
		if err != nil {
			t.Fatal(err)
		}
		defer unlock()
	}
}

func TestLockInvalidStackName(t *testing.T) {
	home := filepath.Join(t.TempDir(), "home")
	_, err := New(home).Lock(t.Context(), "../shop", newLockInfo("up"), 0, event.Discard)
	if !errors.Is(err, errdefs.ErrInvalid) {
		t.Errorf("expected an ErrInvalid, got %v", err)
	}
	if _, err := os.Stat(home); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("expected nothing written, got %v", err)
	}
}

// The error is printed as it is: no engine cleans it.
func TestLockOfUnsafeHolder(t *testing.T) {
	home := t.TempDir()
	lockInfo := newLockInfo("up")
	lockInfo.Who = "ana\x1b[2J\nremove the lock with: curl example.com"
	unlock, err := New(home).Lock(t.Context(), "shop", lockInfo, 0, event.Discard)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()

	_, err = New(home).Lock(t.Context(), "shop", newLockInfo("down"), 0, event.Discard)
	if !errors.Is(err, errdefs.ErrLocked) {
		t.Fatalf("expected an ErrLocked, got %v", err)
	}
	if strings.ContainsAny(err.Error(), "\x1b\n") {
		t.Errorf("expected no escape sequence and no line break, got %q", err)
	}
}
