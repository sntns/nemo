package records

import (
	"slices"
)

// RemoveTarget removes the records of a target. It does nothing if the stack does
// not have this target. An installation that remains may have a pending run on
// this target. nemo cannot read the end of this run any more, so the run is
// recorded as failed.
func (s *StackRecords) RemoveTarget(targetID TargetID) {
	if s == nil {
		return
	}
	_, isOtherTarget := s.OtherTargets[targetID.String()]
	if !isOtherTarget && !slices.Contains(s.ListTargets(), targetID) {
		return
	}
	if !isOtherTarget {
		// The stack has this target and it is not one of the others, so it is the
		// selected one. LastOperation belongs to it.
		s.LastOperation = Operation{}
	}
	delete(s.OtherTargets, targetID.String())
	delete(s.Addresses, targetID.String())
	for installationName, installation := range s.Installations {
		if installation.TargetID() == targetID {
			delete(s.Installations, installationName)
		}
	}

	for _, installation := range s.Installations {
		if installation.PendingRun != nil && installation.PendingRun.Target == targetID {
			installation.failPendingRunOfRemovedTarget()
		}
	}
	for _, otherTarget := range s.OtherTargets {
		for _, installation := range otherTarget.Installations {
			if installation.PendingRun != nil && installation.PendingRun.Target == targetID {
				installation.failPendingRunOfRemovedTarget()
			}
		}
	}
}

// failPendingRunOfRemovedTarget moves the pending run to the finished runs, as
// a failure.
func (i *Installation) failPendingRunOfRemovedTarget() {
	failedRun := i.PendingRun.ToRun(Failed)
	failedRun.Message = "the result of this run was never read, because the records of " + failedRun.Target.String() + " were removed"
	failedRun.Target = TargetID{}
	i.Runs = append(i.Runs, failedRun)
	i.PendingRun = nil
}
