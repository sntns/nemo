// Package recordstest has the tests that every records backend must pass.
package recordstest

import (
	"bytes"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/records"
)

// RunBackendSuite checks that a backend does what the interface records.Backend
// says. Each call of newPlace creates a new, empty place, and returns a
// function that opens a backend on it. Each opened backend plays the role of
// another command.
func RunBackendSuite(t *testing.T, newPlace func(t *testing.T) (openBackend func() records.Backend)) {
	t.Run("Document", func(t *testing.T) { testDocument(t, newPlace(t)) })
	t.Run("Lock", func(t *testing.T) { testLock(t, newPlace(t)) })
	t.Run("ConcurrentLocks", func(t *testing.T) { testConcurrentLocks(t, newPlace(t)) })
}

func testDocument(t *testing.T, openBackend func() records.Backend) {
	ctx := t.Context()

	if _, err := openBackend().Get(ctx); !errors.Is(err, errdefs.ErrNotFound) {
		t.Fatalf("Get without a document: expected ErrNotFound, got %v", err)
	}

	documents := [][]byte{
		[]byte("one"),
		bytes.Repeat([]byte("large "), 2<<20),
		[]byte("two"),
	}
	for _, document := range documents {
		if err := openBackend().Put(ctx, document); err != nil {
			t.Fatal(err)
		}
		readDocument, err := openBackend().Get(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(readDocument, document) {
			t.Fatalf("Get: expected the %d bytes that were written, got %d other bytes", len(document), len(readDocument))
		}
	}

	if err := openBackend().Delete(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := openBackend().Get(ctx); !errors.Is(err, errdefs.ErrNotFound) {
		t.Fatalf("Get after Delete: expected ErrNotFound, got %v", err)
	}
	if err := openBackend().Delete(ctx); err != nil {
		t.Fatalf("Delete without a document: expected no error, got %v", err)
	}
}

func testLock(t *testing.T, openBackend func() records.Backend) {
	ctx := t.Context()
	holderInfo := records.LockInfo{
		ID:        "1",
		Operation: "up",
		Who:       "dev@laptop",
		PID:       4211,
		Created:   time.Now().UTC(),
	}
	otherInfo := records.LockInfo{
		ID:        "2",
		Operation: "down",
		Who:       "ci@runner",
	}
	holder := openBackend()
	other := openBackend()

	if err := other.Unlock(ctx, "1"); !errors.Is(err, errdefs.ErrNotFound) {
		t.Fatalf("Unlock without a lock: expected ErrNotFound, got %v", err)
	}
	holderLockID, err := holder.Lock(ctx, holderInfo)
	if err != nil {
		t.Fatal(err)
	}

	_, err = other.Lock(ctx, otherInfo)
	var lockError *records.LockError
	if !errors.As(err, &lockError) {
		t.Fatalf("a second Lock: expected a LockError, got %v", err)
	}
	if lockError.Info.Who != holderInfo.Who || !lockError.Info.Created.Equal(holderInfo.Created) {
		t.Fatalf("a second Lock: expected the info of the holder, %+v, got %+v", holderInfo, lockError.Info)
	}

	// The lock does not protect the document, and Delete does not remove it.
	if err := other.Put(ctx, []byte("x")); err != nil {
		t.Fatalf("Put without the lock: expected no error, got %v", err)
	}
	if err := holder.Put(ctx, []byte("y")); err != nil {
		t.Fatal(err)
	}
	if err := holder.Delete(ctx); err != nil {
		t.Fatal(err)
	}
	if err := other.Unlock(ctx, "3"); !errors.Is(err, errdefs.ErrNotFound) {
		t.Fatalf("Unlock with another ID: expected ErrNotFound, got %v", err)
	}
	if _, err := other.Lock(ctx, otherInfo); !errors.As(err, &lockError) {
		t.Fatalf("Lock after Delete: expected a LockError, got %v", err)
	}

	if err := holder.Unlock(ctx, holderLockID); err != nil {
		t.Fatal(err)
	}
	otherLockID, err := other.Lock(ctx, otherInfo)
	if err != nil {
		t.Fatalf("Lock after Unlock: expected no error, got %v", err)
	}
	if err := other.Unlock(ctx, otherLockID); err != nil {
		t.Fatal(err)
	}
}

func testConcurrentLocks(t *testing.T, openBackend func() records.Backend) {
	backends := map[string]records.Backend{}
	for _, lockID := range []string{"1", "2", "3", "4", "5", "6", "7", "8"} {
		backends[lockID] = openBackend()
	}

	var mu sync.Mutex
	acquiredLockIDs := []string{}
	var wg sync.WaitGroup
	for lockID, backend := range backends {
		wg.Go(func() {
			_, err := backend.Lock(t.Context(), records.LockInfo{ID: lockID})
			if errors.Is(err, errdefs.ErrLocked) {
				return
			}
			if err != nil {
				t.Error(err)
				return
			}
			mu.Lock()
			defer mu.Unlock()
			acquiredLockIDs = append(acquiredLockIDs, lockID)
		})
	}
	wg.Wait()

	if len(acquiredLockIDs) != 1 {
		t.Fatalf("expected one backend to get the lock, got %v", acquiredLockIDs)
	}
	lockID := acquiredLockIDs[0]
	if err := backends[lockID].Unlock(t.Context(), lockID); err != nil {
		t.Fatal(err)
	}
}
