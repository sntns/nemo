package records

// ListPresentVersions returns the bundle version of each installation that is
// present on the target: see IsPresent. An installation whose install failed is
// in the list, although its Installed is false.
func (s *StackRecords) ListPresentVersions() map[string]string {
	versions := map[string]string{}
	if s == nil {
		return versions
	}
	for installationName, installation := range s.Installations {
		if installation.IsPresent() {
			versions[installationName] = installation.Bundle.Version
		}
	}
	return versions
}
