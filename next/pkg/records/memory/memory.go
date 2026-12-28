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

var _ records.Store = (*Store)(nil)

// Store is a records.Store in memory.
type Store struct {
	mu       sync.Mutex
	document []byte
	// lockInfo is nil when the records are not locked.
	lockInfo *records.LockInfo
}

// New returns a store that has this document. If the document is nil, the
// store is empty.
func New(document []byte) *Store {
	return &Store{document: document}
}

// Document returns a copy of the document, for the caller to save.
func (s *Store) Document() []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.document)
}

func (s *Store) Describe() string {
	return "memory"
}

func (s *Store) Get(context.Context) ([]byte, error) {
	document := s.Document()
	if document == nil {
		return nil, errdefs.Errorf(errdefs.ErrNotFound, "no records in memory")
	}
	return document, nil
}

func (s *Store) Put(_ context.Context, document []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.document = slices.Clone(document)
	return nil
}

func (s *Store) Delete(context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.document = nil
	return nil
}

func (s *Store) Lock(_ context.Context, info records.LockInfo) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.lockInfo != nil {
		return "", &records.LockError{Info: *s.lockInfo}
	}
	s.lockInfo = &info
	return info.ID, nil
}

func (s *Store) Unlock(_ context.Context, lockID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.lockInfo == nil || s.lockInfo.ID != lockID {
		return errdefs.Errorf(errdefs.ErrNotFound, "no lock %s", lockID)
	}
	s.lockInfo = nil
	return nil
}
