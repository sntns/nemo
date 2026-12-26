package store

import "github.com/sntns/nemo/next/pkg/driver"

// ListRecordedRuns returns the IDs of the runs, among these run objects, whose end
// is recorded. An installation only keeps its last runs. A run object has the ID of the
// previous run, whose end was recorded before: this run is in the list too, even if the
// records no longer have it.
func (r *Recorder) ListRecordedRuns(runObjects []driver.RunObject) map[string]bool {
	r.mu.Lock()
	defer r.mu.Unlock()

	previousRunIDs := map[string]string{}
	for _, runObject := range runObjects {
		previousRunIDs[runObject.RunID] = runObject.PreviousRunID
	}
	recordedRunIDs := map[string]bool{}
	for _, recordedInstallation := range r.stackRecords.Installations {
		for _, run := range recordedInstallation.Runs {
			runID := run.ID
			for runID != "" && !recordedRunIDs[runID] {
				recordedRunIDs[runID] = true
				runID = previousRunIDs[runID]
			}
		}
	}
	return recordedRunIDs
}
