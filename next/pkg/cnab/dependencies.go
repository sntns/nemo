package cnab

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/Masterminds/semver/v3"
)

// DependenciesExtension has the bundles that a bundle requires (cnab-spec 500).
var DependenciesExtension = Extension[Dependencies]{
	Key:       "io.cnab.dependencies",
	Shorthand: "dependencies",
	Schema:    "io.cnab.dependencies.schema.json",
}

// Dependencies is the content of DependenciesExtension.
type Dependencies struct {
	// Sequence is the order of the dependencies, by their keys in Requires.
	Sequence []string `json:"sequence,omitempty"`
	// Requires has the dependencies. The bundle chooses the key of each one.
	Requires map[string]Dependency `json:"requires,omitempty"`
}

// Dependency is a bundle that another bundle requires.
type Dependency struct {
	// Name is the key of the dependency in Requires. ListBySequence sets it.
	Name string `json:"-"`
	// Bundle is the address of the bundle, REGISTRY/NAME:TAG. The tag is
	// optional.
	Bundle string `json:"bundle"`
	// Version has the accepted versions. It is nil if any version is.
	Version *DependencyVersion `json:"version,omitempty"`
}

// DependencyVersion has the versions of a dependency that a bundle accepts.
type DependencyVersion struct {
	// Ranges are ranges of semantic versions, such as 1.2.x. A version has to be
	// in one of them.
	Ranges []string `json:"ranges,omitempty"`
	// AllowPrereleases is true if a prerelease is accepted.
	AllowPrereleases bool `json:"prereleases,omitempty"`
}

// ListBySequence returns the dependencies in the order of the sequence, or by
// name if the sequence does not have each of them once.
func (dependencies Dependencies) ListBySequence() []Dependency {
	names := dependencies.Sequence
	sortedNames := slices.Sorted(maps.Keys(dependencies.Requires))
	if !slices.Equal(slices.Sorted(slices.Values(names)), sortedNames) {
		names = sortedNames
	}

	orderedDependencies := []Dependency{}
	for _, name := range names {
		dependency := dependencies.Requires[name]
		dependency.Name = name
		orderedDependencies = append(orderedDependencies, dependency)
	}
	return orderedDependencies
}

// CheckVersion returns an error if the bundle does not accept this version of the
// dependency. A prerelease is accepted only if the bundle says so, even in a
// range (cnab-spec 500, requires).
func (dependency Dependency) CheckVersion(version string) error {
	if dependency.Version == nil || len(dependency.Version.Ranges) == 0 {
		return nil
	}

	// A tag has no +, so the build metadata of a version is after a _ in it:
	// v1.2.3_build4.
	semanticVersion, err := semver.NewVersion(strings.Replace(version, "_", "+", 1))
	if err != nil {
		return fmt.Errorf("version %s is not a semantic version", version)
	}
	if semanticVersion.Prerelease() != "" && !dependency.Version.AllowPrereleases {
		return fmt.Errorf("version %s is a prerelease, which the dependency does not allow", version)
	}

	ranges := strings.Join(dependency.Version.Ranges, " || ")
	constraint, err := semver.NewConstraint(ranges)
	if err != nil {
		return fmt.Errorf("invalid version ranges %s: %w", ranges, err)
	}
	if !constraint.Check(semanticVersion) {
		return fmt.Errorf("version %s is not in the allowed ranges %s", version, strings.Join(dependency.Version.Ranges, ", "))
	}
	return nil
}
