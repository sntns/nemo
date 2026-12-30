package records

import (
	"maps"
	"slices"
)

// ListTargetsThatShare returns the other targets that use the same installation. There are
// some if the installation is on no target, and if other targets have a part of the stack.
// The previous targets, which the caller left, do not count.
func (s *StackRecords) ListTargetsThatShare(installationName string, previousTargets []string) []string {
	installation := s.Installations[installationName]
	if !installation.IsPresent() || !installation.TargetID().IsZero() {
		return nil
	}
	var targetNames []string
	for _, targetName := range slices.Sorted(maps.Keys(s.ListInstallationsByOtherTarget())) {
		if !slices.Contains(previousTargets, targetName) {
			targetNames = append(targetNames, targetName)
		}
	}
	return targetNames
}
