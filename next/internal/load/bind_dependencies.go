package load

import (
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/sntns/nemo/next/internal/didyoumean"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/manifest"
)

// BindDependencies finds the installation that gives each dependency of a bundle,
// by the alias that the bundle gives the dependency. It is the one that the
// manifest names; or else the only one whose bundle comes from the required
// repository, which an external installation has to declare; or else the one that
// has the name of that repository. The name that a bundle gives itself does not
// count. A bundle that lacks one is a problem, and none of its dependencies is
// bound.
func BindDependencies(stackManifest *manifest.Manifest, bundles map[string]RenderedBundle) (map[string]map[string]string, errdefs.Diagnostics) {
	repositories := map[string]string{}
	for _, installation := range stackManifest.Installations {
		address := ""
		if installation.External != nil {
			address = installation.External.Repository
		} else {
			address, _ = stackManifest.BundleAddress(installation) //nolint:errcheck // Validate refuses an address that is none
		}
		parsedAddress, err := manifest.ParseAddress(address)
		if err != nil {
			continue
		}
		repositories[installation.Name] = parsedAddress.Repository()
	}

	boundDependencies := map[string]map[string]string{}
	var problems errdefs.Diagnostics
	for _, installationName := range slices.Sorted(maps.Keys(bundles)) {
		installation, _ := stackManifest.FindInstallation(installationName)
		bundle := bundles[installationName]
		requiredDependencies := bundle.listRequiredDependencies()
		installationDependencies := map[string]string{}
		var installationProblems errdefs.Diagnostics

		for _, alias := range slices.Sorted(maps.Keys(installation.Dependencies)) {
			_, isRequired := requiredDependencies[alias]
			if isRequired {
				continue
			}
			suggestion := didyoumean.FormatSuggestion(alias, slices.Sorted(maps.Keys(requiredDependencies)))
			problem := errdefs.NewErrorDiagnostic(installationName, errdefs.ErrInvalid, "dependency %s is not declared by bundle %s", alias, bundle.Reference())
			installationProblems = append(installationProblems, problem.WithDetail(suggestion))
		}

		for _, alias := range slices.Sorted(maps.Keys(requiredDependencies)) {
			dependencyName, isGiven := installation.Dependencies[alias]
			if isGiven {
				installationDependencies[alias] = dependencyName
				continue
			}

			requiredBundle := requiredDependencies[alias].Bundle
			requiredAddress, err := manifest.ParseAddress(requiredBundle)
			if err != nil {
				installationProblems = append(installationProblems, errdefs.NewErrorDiagnostic(installationName, errdefs.ErrInvalid, "dependency %s: %v", alias, err))
				continue
			}
			var candidateNames []string
			for _, candidate := range stackManifest.Installations {
				if repositories[candidate.Name] == requiredAddress.Repository() {
					candidateNames = append(candidateNames, candidate.Name)
				}
			}
			if len(candidateNames) == 0 {
				repositoryName := path.Base(requiredAddress.Repository())
				_, isListed := stackManifest.FindInstallation(repositoryName)
				if isListed {
					candidateNames = append(candidateNames, repositoryName)
				}
			}

			remedy := errdefs.Remedy{
				Code:         errdefs.RemedyBindDependency,
				Installation: installationName,
				Dependency:   alias,
			}
			if len(candidateNames) == 0 {
				problem := errdefs.NewErrorDiagnostic(installationName, errdefs.ErrInvalid, "dependency %s (%s) is not provided by any installation of the stack", alias, requiredBundle)
				installationProblems = append(installationProblems, problem.WithRemedy(remedy))
				continue
			}
			if len(candidateNames) > 1 {
				problem := errdefs.NewErrorDiagnostic(installationName, errdefs.ErrInvalid, "dependency %s is provided by several installations: %s", alias, strings.Join(candidateNames, ", "))
				installationProblems = append(installationProblems, problem.WithRemedy(remedy))
				continue
			}
			installationDependencies[alias] = candidateNames[0]
		}

		if len(installationProblems) > 0 {
			problems = append(problems, installationProblems...)
			continue
		}
		boundDependencies[installationName] = installationDependencies
	}
	return boundDependencies, problems
}
