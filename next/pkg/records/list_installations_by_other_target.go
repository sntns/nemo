package records

import (
	"maps"
	"slices"
)

// ListInstallationsByOtherTarget returns the names of the installations that are
// present on each other target.
func (s *StackRecords) ListInstallationsByOtherTarget() map[string][]string {
	installationsByTarget := map[string][]string{}
	if s == nil {
		return installationsByTarget
	}
	for targetName, otherTarget := range s.OtherTargets {
		for _, installationName := range slices.Sorted(maps.Keys(otherTarget.Installations)) {
			if otherTarget.Installations[installationName].IsPresent() {
				installationsByTarget[targetName] = append(installationsByTarget[targetName], installationName)
			}
		}
	}
	return installationsByTarget
}
