package store_test

import (
	"context"
	"errors"
	"testing"

	"github.com/sntns/nemo/next/internal/store"
	"github.com/sntns/nemo/next/pkg/records"
	"github.com/sntns/nemo/next/pkg/records/memory"
)

func newStore(recordsStore records.Store) *store.StackRecordsStore {
	return store.NewStackRecordsStore(recordsStore, "shop", "ana@mac, nemo test", nil)
}

var errConnectionReset = errors.New("connection reset by peer")

// unreadableStore fails to read the document.
type unreadableStore struct {
	records.Store
}

func (b unreadableStore) Get(context.Context) ([]byte, error) {
	return nil, errConnectionReset
}

// unwritableStore fails to write the document.
type unwritableStore struct {
	records.Store
}

func (b unwritableStore) Put(context.Context, []byte) error {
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
	_, err := newStore(unreadableStore{memory.New(nil)}).Load(t.Context())
	if !errors.Is(err, errConnectionReset) {
		t.Errorf("expected the error of the store, got %v", err)
	}
}
