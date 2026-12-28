package records

import "slices"

// ListRuns returns the runs of an installation on every target, with the
// pending runs. The oldest comes first. isRecorded is false if the records do
// not have the installation.
func (s *StackRecords) ListRuns(installationName string) (runs []Run, isRecorded bool) {
	installation := s.Installations[installationName]
	if installation != nil {
		isRecorded = true
		runs = append(runs, installation.Runs...)
		if installation.PendingRun != nil {
			runs = append(runs, installation.PendingRun.ToRun(Running))
		}
	}
	for _, otherTarget := range s.OtherTargets {
		installation := otherTarget.Installations[installationName]
		if installation != nil {
			isRecorded = true
			runs = append(runs, installation.Runs...)
			if installation.PendingRun != nil {
				runs = append(runs, installation.PendingRun.ToRun(Running))
			}
		}
	}
	slices.SortStableFunc(runs, func(a, b Run) int {
		return a.Created.Compare(b.Created)
	})
	return runs, isRecorded
}
