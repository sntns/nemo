package engine

import (
	"context"

	"github.com/sntns/nemo/internal/load"
	"github.com/sntns/nemo/internal/recovery"
	"github.com/sntns/nemo/internal/store"
	"github.com/sntns/nemo/pkg/records"
)

// recoverRunsWithoutLock recovers the runs for a plan or for the check of a new stack. It
// needs no lock and writes nothing. It returns the records with the end of these runs, in
// memory.
//
// After the records were read, another command may have recorded the end of a run, then
// removed its run object. The run would look lost. So if there is a run to record, the
// records are read again, until no other command has changed them.
func (s *stackSession) recoverRunsWithoutLock(ctx context.Context, connection targetConnection, bundleLoader load.BundleLoader, stackRecords *records.StackRecords, manifestBundles load.ManifestBundles) (*records.StackRecords, recovery.RecoveredRuns, error) {
	for {
		recorder := store.NewDryRunRecorder(stackRecords, s.getMaxRuns(), s.engine.now)
		recoveredRuns, err := s.newRecoverer(connection, bundleLoader, recorder).RecoverRuns(ctx, manifestBundles)
		if err != nil {
			return nil, recovery.RecoveredRuns{}, err
		}
		// There is a note for each run that was recorded.
		if len(recoveredRuns.Notes) == 0 {
			return recorder.StackRecords(), recoveredRuns, nil
		}

		reloadedRecords, err := s.recordsStore.Load(ctx)
		if err != nil {
			return nil, recovery.RecoveredRuns{}, err
		}
		serial := int64(0)
		if stackRecords != nil {
			serial = stackRecords.Serial
		}
		reloadedSerial := int64(0)
		if reloadedRecords != nil {
			reloadedSerial = reloadedRecords.Serial
		}
		if reloadedSerial == serial {
			return recorder.StackRecords(), recoveredRuns, nil
		}
		// reloadedRecords is nil if the other command removed the records.
		reloadedRecords.SelectTarget(connection.targetID)
		stackRecords = reloadedRecords
	}
}
