package store_test

import (
	"context"
	"errors"
	"testing"

	"github.com/sntns/nemo/next/internal/store"
	"github.com/sntns/nemo/next/pkg/records"
	"github.com/sntns/nemo/next/pkg/records/memory"
)

func newStore(backend records.Backend) *store.Store {
	return store.New(backend, "shop", "ana@mac, nemo test", nil)
}

var errConnectionReset = errors.New("connection reset by peer")

// unreadableBackend fails to read the document.
type unreadableBackend struct {
	records.Backend
}

func (b unreadableBackend) Get(context.Context) ([]byte, error) {
	return nil, errConnectionReset
}

// unwritableBackend fails to write the document.
type unwritableBackend struct {
	records.Backend
}

func (b unwritableBackend) Put(context.Context, []byte) error {
	return errConnectionReset
}

func TestLoadWithoutRecords(t *testing.T) {
	stackRecords, err := newStore(memory.New(nil)).Load(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if stackRecords != nil {
		t.Errorf("expected no records, got %+v", stackRecords)
	}
}

// If this returned no records, a command would install the stack again.
func TestLoadError(t *testing.T) {
	_, err := newStore(unreadableBackend{memory.New(nil)}).Load(t.Context())
	if !errors.Is(err, errConnectionReset) {
		t.Errorf("expected the error of the backend, got %v", err)
	}
}
