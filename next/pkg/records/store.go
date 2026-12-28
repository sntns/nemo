package records

import (
	"context"
	"fmt"

	"github.com/sntns/nemo/next/pkg/plugin"
)

// Store saves one document, which has the records of a stack, and the lock of
// this document. It is opened at the Location of the document. It never reads
// the content.
type Store interface {
	// Get returns the document, or errdefs.ErrNotFound if there is none.
	Get(ctx context.Context) ([]byte, error)
	// Put replaces the document. A concurrent reader gets the previous document
	// or the new one, never a mix. Put does not check the lock, because nemo
	// takes it before.
	Put(ctx context.Context, document []byte) error
	// Delete removes the document, but not the lock. It does nothing if there
	// is no document.
	Delete(ctx context.Context) error
	// Lock takes the lock and returns the ID to unlock it with. It does not
	// wait. The error is a *LockError if somebody else has the lock.
	Lock(ctx context.Context, info LockInfo) (lockID string, err error)
	// Unlock removes the lock that has this ID, even if another process took
	// it: the user may have to remove the lock of a killed nemo. The error is
	// errdefs.ErrNotFound if there is no lock, or if it has another ID.
	Unlock(ctx context.Context, lockID string) error
	// Describe returns the place of the document to show to the user, such as
	// s3://bucket/shop.
	Describe() string
}

// StackLister is implemented by a Store that can list stacks. To list them,
// nemo opens the Store at the location that a manifest gives, which is the
// parent of the locations of its stacks. It then only calls ListStacks.
type StackLister interface {
	// ListStacks returns the names of the stacks that have records in this place.
	ListStacks(ctx context.Context) ([]string, error)
}

// StoreFactories has the stores that nemo knows, by URL scheme. A factory
// checks the location and does not connect to it.
type StoreFactories map[string]func(Location) (Store, error)

// Open returns the store of the location.
func (f StoreFactories) Open(location Location) (Store, error) {
	openStore, err := plugin.Find("records", f, location.Scheme)
	if err != nil {
		return nil, err
	}
	recordsStore, err := openStore(location)
	if err != nil {
		return nil, fmt.Errorf("records %s: %w", location.Scheme, err)
	}
	return recordsStore, nil
}
