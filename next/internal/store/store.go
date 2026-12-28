// Package store reads and writes the records of a stack on a records.Store.
// StackRecordsStore loads them and holds their lock. Recorder writes them during a command
// that has the lock.
package store

import (
	"context"
	"fmt"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/records"
)

// StackRecordsStore reads and writes the records of one stack in a records.Store, which
// only knows a document.
type StackRecordsStore struct {
	store     records.Store
	stackName string
	writer    string
	events    event.Sink
	// SavedByCaller is true if the store only keeps the document in memory, and
	// the caller saves it when the command ends, as Terraform does. If nemo is killed
	// before that, what it recorded is lost.
	SavedByCaller bool
}

// NewStackRecordsStore returns the store of the records of a stack. writer is saved in the
// records as the author of each write.
func NewStackRecordsStore(store records.Store, stackName, writer string, events event.Sink) *StackRecordsStore {
	return &StackRecordsStore{
		store:     store,
		stackName: stackName,
		writer:    writer,
		events:    event.SinkOrDiscard(events),
	}
}

// Describe returns the place of the records, for a person.
func (s *StackRecordsStore) Describe() string {
	return s.store.Describe()
}

// Load returns the records, or nil if there are none.
func (s *StackRecordsStore) Load(ctx context.Context) (*records.StackRecords, error) {
	document, err := s.store.Get(ctx)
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

func (s *StackRecordsStore) saveStackRecords(ctx context.Context, stackRecords *records.StackRecords) error {
	stackRecords.SchemaVersion = records.SchemaVersion
	stackRecords.Name = s.stackName
	stackRecords.Writer = s.writer
	stackRecords.Serial++
	stackRecords.RemoveUnusedBundles()
	document, err := stackRecords.Encode()
	if err != nil {
		return err
	}
	return s.store.Put(ctx, document)
}

// Remove removes the records.
func (s *StackRecordsStore) Remove(ctx context.Context) error {
	return s.store.Delete(ctx)
}
