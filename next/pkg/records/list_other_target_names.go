package records

import (
	"slices"
)

// ListOtherTargetNames returns the names of the other targets where the
// installation is present, such as "swarm k2x9".
func (s *StackRecords) ListOtherTargetNames(installationName string) []string {
	var targetNames []string
	for targetName, installationNames := range s.ListInstallationsByOtherTarget() {
		if slices.Contains(installationNames, installationName) {
			targetNames = append(targetNames, targetName)
		}
	}
	slices.Sort(targetNames)
	return targetNames
}
