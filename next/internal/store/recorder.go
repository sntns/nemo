package store

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/sntns/nemo/next/pkg/records"
)

// Recorder writes the records of a stack during a command that has the lock. The
// installations of a command run in parallel and share one Recorder.
type Recorder struct {
	// store is nil for a dry run, which writes nothing.
	store *StackRecordsStore
	// maxRuns is how many finished runs each installation keeps; 0 keeps them all.
	maxRuns int
	now     func() time.Time

	mu           sync.Mutex
	stackRecords *records.StackRecords
}

// NewRecorder returns a recorder that starts from the records that were loaded, or from
// empty ones if stackRecords is nil, and saves each change in the store.
func NewRecorder(store *StackRecordsStore, stackRecords *records.StackRecords, maxRuns int, now func() time.Time) *Recorder {
	if stackRecords == nil {
		stackRecords = &records.StackRecords{}
	}
	return &Recorder{
		store:        store,
		maxRuns:      maxRuns,
		now:          now,
		stackRecords: stackRecords,
	}
}

// NewDryRunRecorder returns a recorder that starts from the records that were loaded,
// or from empty ones if stackRecords is nil, and keeps each change in memory. It
// writes nothing.
func NewDryRunRecorder(stackRecords *records.StackRecords, maxRuns int, now func() time.Time) *Recorder {
	return NewRecorder(nil, stackRecords, maxRuns, now)
}

// MustKeepRunObjects returns true if a run object has to stay after the end of its run is
// recorded. Terraform saves the records only when the command ends. Until then, the run
// object is the only copy of the end of the run.
func (r *Recorder) MustKeepRunObjects() bool {
	return r.store != nil && r.store.SavedByCaller
}

// StackRecords returns a copy of the records.
func (r *Recorder) StackRecords() *records.StackRecords {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.stackRecords.Clone()
}

// Update changes the records and saves them. If they cannot be saved, the change
// is dropped.
func (r *Recorder) Update(ctx context.Context, change func(*records.StackRecords)) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	updatedRecords := r.stackRecords.Clone()
	change(updatedRecords)
	if r.store != nil {
		if err := r.store.saveStackRecords(ctx, updatedRecords); err != nil {
			return err
		}
	}
	r.stackRecords = updatedRecords
	return nil
}

// appendRun adds a finished run, and removes the oldest ones beyond maxRuns.
func (r *Recorder) appendRun(recordedInstallation *records.Installation, run records.Run) {
	recordedInstallation.Runs = append(recordedInstallation.Runs, run)
	if r.maxRuns > 0 && len(recordedInstallation.Runs) > r.maxRuns {
		recordedInstallation.Runs = slices.Delete(recordedInstallation.Runs, 0, len(recordedInstallation.Runs)-r.maxRuns)
	}
}
