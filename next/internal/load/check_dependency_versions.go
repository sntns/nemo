package load

import (
	"maps"
	"slices"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/records"
)

// CheckDependencyVersions checks that the version of each dependency is one that
// the bundle allows: the version read for this command, or else the installed one.
// An external installation has no version, and any bundle accepts it.
func (m ManifestBundles) CheckDependencyVersions(stackRecords *records.StackRecords) errdefs.Diagnostics {
	var problems errdefs.Diagnostics
	for _, installationName := range slices.Sorted(maps.Keys(m.Installations)) {
		installation := m.Installations[installationName]
		requiredDependencies := installation.Bundle.listRequiredDependencies()
		for _, alias := range slices.Sorted(maps.Keys(requiredDependencies)) {
			requiredDependency := requiredDependencies[alias]
			dependencyName := installation.Dependencies[alias]

			version := m.Bundles[dependencyName].Version
			installedDependency := stackRecords.Installations[dependencyName]
			if version == "" && installedDependency != nil {
				version = installedDependency.Bundle.Version
			}
			if version == "" {
				continue
			}
			if err := requiredDependency.CheckVersion(version); err != nil {
				problems = append(problems, errdefs.NewErrorDiagnostic(installationName, errdefs.ErrInvalid, "dependency %s (%s) cannot be provided by %s: %v", alias, requiredDependency.Bundle, dependencyName, err))
			}
		}
	}
	return problems
}
