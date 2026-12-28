package s3_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/records"
	"github.com/sntns/nemo/next/pkg/records/recordstest"
	"github.com/sntns/nemo/next/pkg/records/s3"
	"github.com/sntns/nemo/next/pkg/records/s3/s3fake"
)

var errConnectionReset = errors.New("connection reset by peer")

func newStore(bucket *s3fake.Bucket) *s3.Store {
	return s3.New(bucket, "example-state", "nemo/shop")
}

func TestStore(t *testing.T) {
	recordstest.RunStoreSuite(t, func(*testing.T) func() records.Store {
		bucket := s3fake.New()
		return func() records.Store { return newStore(bucket) }
	})
}

// Another version of nemo looks for these objects.
func TestObjectKeys(t *testing.T) {
	bucket := s3fake.New()
	calls := []string{}
	bucket.FailCall = func(call, key string) (bool, error) {
		calls = append(calls, call+" "+key)
		return false, nil
	}
	recordsStore := newStore(bucket)
	if _, err := recordsStore.Lock(t.Context(), records.LockInfo{ID: "01B"}); err != nil {
		t.Fatal(err)
	}
	if err := recordsStore.Put(t.Context(), []byte("{}")); err != nil {
		t.Fatal(err)
	}
	expected := []string{"Create nemo/shop/stack.json.lock", "Put nemo/shop/stack.json"}
	if !slices.Equal(calls, expected) {
		t.Errorf("expected %q, got %q", expected, calls)
	}
}

// The lock is created but the answer is lost: nemo must not wait for its own lock.
func TestLockAnswerLost(t *testing.T) {
	bucket := s3fake.New()
	bucket.FailCall = func(call, _ string) (bool, error) {
		if call == "Create" {
			return true, errConnectionReset
		}
		return false, nil
	}
	recordsStore := newStore(bucket)
	lockID, err := recordsStore.Lock(t.Context(), records.LockInfo{ID: "1"})
	if err != nil {
		t.Fatal(err)
	}
	if err := recordsStore.Unlock(t.Context(), lockID); err != nil {
		t.Fatal(err)
	}
}

// The lock may have been created, and cannot be read: a person needs its ID to
// unlock it.
func TestLockAnswerLostAndUnreadable(t *testing.T) {
	bucket := s3fake.New()
	bucket.FailCall = func(call, _ string) (bool, error) {
		if call == "Create" || call == "Get" {
			return true, errConnectionReset
		}
		return false, nil
	}
	recordsStore := newStore(bucket)
	_, err := recordsStore.Lock(t.Context(), records.LockInfo{ID: "01JFX"})
	if !errors.Is(err, errConnectionReset) || errors.Is(err, errdefs.ErrLocked) {
		t.Fatalf("expected the error of the connection, got %v", err)
	}
	if !strings.Contains(err.Error(), "nemo stack unlock STACK 01JFX") {
		t.Fatalf("expected the command that removes the lock in the error, got %v", err)
	}
	bucket.FailCall = nil
	if err := recordsStore.Unlock(t.Context(), "01JFX"); err != nil {
		t.Errorf("expected that ID to unlock, got %v", err)
	}
}

func TestLockNotCreated(t *testing.T) {
	bucket := s3fake.New()
	bucket.FailCall = func(call, _ string) (bool, error) {
		if call == "Create" {
			return false, errConnectionReset
		}
		return false, nil
	}
	_, err := newStore(bucket).Lock(t.Context(), records.LockInfo{ID: "1"})
	if !errors.Is(err, errConnectionReset) || errors.Is(err, errdefs.ErrLocked) {
		t.Fatalf("expected the error of the connection, got %v", err)
	}
}

// The lock is held when nemo tries to create it, and unlocked when it reads it: the
// caller has to try again.
func TestLockUnlockedMeanwhile(t *testing.T) {
	bucket := s3fake.New()
	bucket.FailCall = func(call, _ string) (bool, error) {
		if call == "Create" {
			return false, errdefs.Errorf(errdefs.ErrAlreadyExists, "At least one of the pre-conditions you specified did not hold")
		}
		return false, nil
	}
	if _, err := newStore(bucket).Lock(t.Context(), records.LockInfo{ID: "1"}); !errors.Is(err, errdefs.ErrLocked) {
		t.Fatalf("expected an ErrLocked, got %v", err)
	}
}

func TestLockOutlivesProcess(t *testing.T) {
	ctx := t.Context()
	bucket := s3fake.New()

	// Given the lock of a nemo that was killed
	if _, err := newStore(bucket).Lock(ctx, records.LockInfo{ID: "1", Operation: "up", Who: "ci@runner"}); err != nil {
		t.Fatal(err)
	}

	// When another one tries to take it
	_, err := newStore(bucket).Lock(ctx, records.LockInfo{ID: "2"})

	// Then it learns who has it
	var lockError *records.LockError
	if !errors.As(err, &lockError) {
		t.Fatalf("expected a LockError, got %v", err)
	}
	if lockError.Info.Who != "ci@runner" || !lockError.OutlivesProcess {
		t.Fatalf("expected the lock of ci@runner, that outlives its process, got %+v", lockError)
	}

	// And its ID unlocks it, once, and no later lock
	if err := newStore(bucket).Unlock(ctx, "1"); err != nil {
		t.Fatal(err)
	}
	if err := newStore(bucket).Unlock(ctx, "1"); !errors.Is(err, errdefs.ErrNotFound) {
		t.Errorf("a second Unlock: expected an ErrNotFound, got %v", err)
	}
	if _, err := newStore(bucket).Lock(ctx, records.LockInfo{ID: "2"}); err != nil {
		t.Fatal(err)
	}
	if err := newStore(bucket).Unlock(ctx, "1"); !errors.Is(err, errdefs.ErrNotFound) {
		t.Errorf("Unlock with the ID of a previous lock: expected an ErrNotFound, got %v", err)
	}
}
