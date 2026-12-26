// Package store reads and writes the records of a stack on a records.Backend.
// Store loads them and holds their lock. Recorder writes them during a command
// that has the lock.
package store

import (
	"context"
	"fmt"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/records"
)

// Store is the records of one stack.
type Store struct {
	backend   records.Backend
	stackName string
	writer    string
	events    event.Sink
	// SavedByCaller is true if the backend only keeps the document in memory, and
	// the caller saves it when the command ends, as Terraform does. If nemo is killed
	// before that, what it recorded is lost.
	SavedByCaller bool
}

// New returns the store of a stack. writer is saved in the records as the author
// of each write.
func New(backend records.Backend, stackName, writer string, events event.Sink) *Store {
	return &Store{
		backend:   backend,
		stackName: stackName,
		writer:    writer,
		events:    event.SinkOrDiscard(events),
	}
}

// Describe returns the place of the records, for a person.
func (s *Store) Describe() string {
	return s.backend.Describe()
}

// Load returns the records, or nil if there are none.
func (s *Store) Load(ctx context.Context) (*records.StackRecords, error) {
	document, err := s.backend.Get(ctx)
	if errdefs.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	stackRecords, err := records.Decode(s.stackName, document)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", s.Describe(), err)
	}
	return stackRecords, nil
}

func (s *Store) saveStackRecords(ctx context.Context, stackRecords *records.StackRecords) error {
	stackRecords.SchemaVersion = records.SchemaVersion
	stackRecords.Name = s.stackName
	stackRecords.Writer = s.writer
	stackRecords.Serial++
	stackRecords.RemoveUnusedBundles()
	document, err := stackRecords.Encode()
	if err != nil {
		return err
	}
	return s.backend.Put(ctx, document)
}

// Remove removes the records.
func (s *Store) Remove(ctx context.Context) error {
	return s.backend.Delete(ctx)
}
