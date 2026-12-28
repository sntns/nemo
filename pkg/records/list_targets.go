package records

import (
	"maps"
	"slices"
	"strings"
)

// ListTargets returns the targets of the installations and of the pending runs
// of the stack. If an installation is on no target, the last one is empty.
func (s *StackRecords) ListTargets() []TargetID {
	if s == nil {
		return nil
	}
	targetIDs := map[TargetID]bool{}
	for _, installation := range s.Installations {
		targetIDs[installation.TargetID()] = true
		if installation.PendingRun != nil {
			targetIDs[installation.PendingRun.Target] = true
		}
	}
	for _, otherTarget := range s.OtherTargets {
		for _, installation := range otherTarget.Installations {
			targetIDs[installation.TargetID()] = true
			if installation.PendingRun != nil {
				targetIDs[installation.PendingRun.Target] = true
			}
		}
	}

	return slices.SortedFunc(maps.Keys(targetIDs), func(a, b TargetID) int {
		if a.IsZero() && !b.IsZero() {
			return 1
		}
		if b.IsZero() && !a.IsZero() {
			return -1
		}
		return strings.Compare(a.String(), b.String())
	})
}
