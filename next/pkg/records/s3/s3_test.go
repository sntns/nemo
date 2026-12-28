package s3_test

import (
	"errors"
	"path"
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

func TestListStacks(t *testing.T) {
	tests := []struct {
		name   string
		prefix string
	}{
		{name: "in a folder of the bucket", prefix: "nemo"},
		{name: "in the whole bucket", prefix: ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			bucket := s3fake.New()
			for _, stackName := range []string{"shop", "blog"} {
				recordsStore := s3.New(bucket, "example-state", path.Join(tc.prefix, stackName))
				if err := recordsStore.Put(t.Context(), []byte("{}")); err != nil {
					t.Fatal(err)
				}
			}
			// None of these is a stack of this place.
			for _, key := range []string{
				"terraform.tfstate",
				"stack.json",
				"locked/stack.json.lock",
				"team/bank/stack.json",
				"shop/stack.json.bak",
			} {
				if err := bucket.PutObject(t.Context(), path.Join(tc.prefix, key), []byte("{}")); err != nil {
					t.Fatal(err)
				}
			}
			if err := bucket.PutObject(t.Context(), "nemo-old/vault/stack.json", []byte("{}")); err != nil {
				t.Fatal(err)
			}

			stackNames, err := s3.New(bucket, "example-state", tc.prefix).ListStacks(t.Context())
			if err != nil {
				t.Fatal(err)
			}

			if expected := []string{"blog", "shop"}; !slices.Equal(stackNames, expected) {
				t.Errorf("expected %q, got %q", expected, stackNames)
			}
		})
	}

	t.Run("a bucket that cannot be listed", func(t *testing.T) {
		bucket := s3fake.New()
		bucket.FailCall = func(string, string) (bool, error) {
			return false, errConnectionReset
		}
		_, err := newStore(bucket).ListStacks(t.Context())
		if !errors.Is(err, errConnectionReset) {
			t.Errorf("expected the error of the connection, got %v", err)
		}
	})
}

// The SDK sends the request again if the answer is lost. S3 then answers that the lock
// exists: it is the one of this command.
func TestLockSentTwice(t *testing.T) {
	bucket := s3fake.New()
	bucket.FailCall = func(call, _ string) (bool, error) {
		if call == "Create" {
			return true, errdefs.Errorf(errdefs.ErrAlreadyExists, "At least one of the pre-conditions you specified did not hold")
		}
		return false, nil
	}
	lockID, err := newStore(bucket).Lock(t.Context(), records.LockInfo{ID: "1"})
	if err != nil || lockID != "1" {
		t.Errorf("expected the lock 1, got %q and %v", lockID, err)
	}
}

func TestUnlockErrors(t *testing.T) {
	t.Run("the lock cannot be read", func(t *testing.T) {
		bucket := s3fake.New()
		bucket.FailCall = func(string, string) (bool, error) {
			return false, errConnectionReset
		}
		if err := newStore(bucket).Unlock(t.Context(), "1"); !errors.Is(err, errConnectionReset) {
			t.Errorf("expected the error of the connection, got %v", err)
		}
	})

	t.Run("the lock is damaged", func(t *testing.T) {
		bucket := s3fake.New()
		if err := bucket.PutObject(t.Context(), "nemo/shop/stack.json.lock", []byte("{")); err != nil {
			t.Fatal(err)
		}
		if err := newStore(bucket).Unlock(t.Context(), "1"); !errors.Is(err, errdefs.ErrIntegrity) {
			t.Errorf("expected an ErrIntegrity, got %v", err)
		}
	})
}

func TestDescribe(t *testing.T) {
	if place := newStore(s3fake.New()).Describe(); place != "s3://example-state/nemo/shop" {
		t.Errorf("expected s3://example-state/nemo/shop, got %s", place)
	}
}

// Nobody can unlock it with an ID: the object must be removed.
func TestLockDamaged(t *testing.T) {
	bucket := s3fake.New()
	if err := bucket.PutObject(t.Context(), "nemo/shop/stack.json.lock", []byte("{")); err != nil {
		t.Fatal(err)
	}
	_, err := newStore(bucket).Lock(t.Context(), records.LockInfo{ID: "1"})
	if !errors.Is(err, errdefs.ErrIntegrity) || !strings.Contains(err.Error(), "remove the object s3://example-state/nemo/shop/stack.json.lock") {
		t.Errorf("expected what to remove, got %v", err)
	}
	if err != nil && strings.Contains(err.Error(), "unlock") {
		t.Errorf("expected no unlock command, got %v", err)
	}
}

func TestLockRefused(t *testing.T) {
	refusal := errdefs.Errorf(s3.ErrRefused, "S3 answers 403 AccessDenied")

	t.Run("nothing can be read either", func(t *testing.T) {
		bucket := s3fake.New()
		bucket.FailCall = func(string, string) (bool, error) {
			return false, refusal
		}
		_, err := newStore(bucket).Lock(t.Context(), records.LockInfo{ID: "1"})
		if !errors.Is(err, s3.ErrRefused) || strings.Contains(err.Error(), "unlock") {
			t.Errorf("expected only the refusal, got %v", err)
		}
	})

	t.Run("there is the lock of another nemo", func(t *testing.T) {
		bucket := s3fake.New()
		if _, err := newStore(bucket).Lock(t.Context(), records.LockInfo{ID: "1"}); err != nil {
			t.Fatal(err)
		}
		bucket.FailCall = func(call, _ string) (bool, error) {
			if call == "Create" {
				return false, refusal
			}
			return false, nil
		}
		_, err := newStore(bucket).Lock(t.Context(), records.LockInfo{ID: "2"})
		if !errors.Is(err, s3.ErrRefused) || errors.Is(err, errdefs.ErrLocked) {
			t.Errorf("expected only the refusal, got %v", err)
		}
	})

	// The answer to the first request was lost, and the login ended before the second one.
	t.Run("the lock was created before", func(t *testing.T) {
		bucket := s3fake.New()
		bucket.FailCall = func(call, _ string) (bool, error) {
			if call == "Create" {
				return true, refusal
			}
			return false, nil
		}
		lockID, err := newStore(bucket).Lock(t.Context(), records.LockInfo{ID: "1"})
		if err != nil || lockID != "1" {
			t.Errorf("expected the lock 1, got %q and %v", lockID, err)
		}
	})
}
