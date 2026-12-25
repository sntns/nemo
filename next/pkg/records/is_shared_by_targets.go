package records

// IsSharedByTargets reports whether several targets use the same installation.
// It is the case if the installation is on no target, and if other targets have
// a part of the stack.
func (s *StackRecords) IsSharedByTargets(installationName string) bool {
	installation := s.Installations[installationName]
	if !installation.IsPresent() || !installation.TargetID().IsZero() {
		return false
	}
	return len(s.ListInstallationsByOtherTarget()) > 0
}
