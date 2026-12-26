package inputs

import (
	"maps"
	"slices"

	"github.com/sntns/nemo/next/internal/load"
	"github.com/sntns/nemo/next/pkg/plan"
)

// ListSecretInputs returns the names of the inputs that an installation is given and
// whose value the records do not have, whatever the action.
func ListSecretInputs(installation load.Installation) plan.InputNames {
	document := installation.Bundle.Document
	var secretInputs plan.InputNames
	for _, parameterName := range slices.Sorted(maps.Keys(installation.ManifestInstallation.Parameters)) {
		_, isDeclared := document.Parameters[parameterName]
		if !isDeclared {
			continue
		}
		if document.IsSensitiveParameter(parameterName) || slices.Contains(installation.ManifestInstallation.Sensitive, parameterName) {
			secretInputs.Parameters = append(secretInputs.Parameters, parameterName)
		}
	}
	for _, credentialName := range slices.Sorted(maps.Keys(document.Credentials)) {
		_, isGiven := findCredential(installation.ManifestInstallation.Credentials, credentialName)
		if isGiven {
			secretInputs.Credentials = append(secretInputs.Credentials, credentialName)
		}
	}
	return secretInputs
}
