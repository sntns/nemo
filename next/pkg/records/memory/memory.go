// Package memory keeps the records in memory, for a caller that saves them
// itself. The Terraform provider saves them in the state of its resource. The
// lock only works inside this process. Between processes, Terraform locks its
// own state.
package memory

import (
	"context"
	"slices"
	"sync"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/records"
)

var _ records.Backend = (*Backend)(nil)

// Backend is a records.Backend in memory.
type Backend struct {
	mu       sync.Mutex
	document []byte
	// lockInfo is nil when the records are not locked.
	lockInfo *records.LockInfo
}

// New returns a backend that has this document. If the document is nil, the
// backend is empty.
func New(document []byte) *Backend {
	return &Backend{document: document}
}

// Document returns a copy of the document, for the caller to save.
func (b *Backend) Document() []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.document)
}

func (b *Backend) Describe() string {
	return "memory"
}

func (b *Backend) Get(context.Context) ([]byte, error) {
	document := b.Document()
	if document == nil {
		return nil, errdefs.Errorf(errdefs.ErrNotFound, "no records in memory")
	}
	return document, nil
}

func (b *Backend) Put(_ context.Context, document []byte) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.document = slices.Clone(document)
	return nil
}

func (b *Backend) Delete(context.Context) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.document = nil
	return nil
}

func (b *Backend) Lock(_ context.Context, info records.LockInfo) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.lockInfo != nil {
		return "", &records.LockError{Info: *b.lockInfo}
	}
	b.lockInfo = &info
	return info.ID, nil
}

func (b *Backend) Unlock(_ context.Context, lockID string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.lockInfo == nil || b.lockInfo.ID != lockID {
		return errdefs.Errorf(errdefs.ErrNotFound, "no lock %s", lockID)
	}
	b.lockInfo = nil
	return nil
}
