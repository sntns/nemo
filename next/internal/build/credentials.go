package build

import (
	"maps"
	"slices"
	"strings"

	"github.com/cnabio/cnab-go/bundle"
	"github.com/compose-spec/compose-go/v2/types"

	"github.com/sntns/nemo/next/pkg/cnab"
	"github.com/sntns/nemo/next/pkg/errdefs"
)

// addCredentials adds a credential for each secret that is read from a variable.
func (b *bundleBuilder) addCredentials(project *types.Project) {
	for _, secretName := range slices.Sorted(maps.Keys(project.Secrets)) {
		variableName := project.Secrets[secretName].Environment
		if variableName == "" {
			continue
		}
		credentialName := convertToParameterName(variableName)
		if strings.HasPrefix(credentialName, reservedParameterPrefix) {
			b.problems = append(b.problems, errdefs.NewErrorDiagnostic("secrets."+secretName+".environment", errdefs.ErrInvalid, "variable %s: names that start with NEMO_ are reserved for nemo", variableName))
			continue
		}
		b.bundle.Credentials[credentialName] = bundle.Credential{
			Location: bundle.Location{EnvironmentVariable: variableName},
			Required: true,
			ApplyTo:  []string{cnab.ActionInstall, cnab.ActionUpgrade},
		}
	}
}
