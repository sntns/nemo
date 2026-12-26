package inputs

import "github.com/sntns/nemo/next/pkg/plan"

// ListMissingInputs returns those of these inputs that neither the command nor the
// manifest gives.
func (r Resolver) ListMissingInputs(neededInputs plan.InputNames, installationName string) plan.InputNames {
	installation := r.CallerInputs.MergeIntoInstallation(r.Manifest, installationName)
	var missingInputs plan.InputNames
	for _, credentialName := range neededInputs.Credentials {
		_, isGiven := findCredential(installation.Credentials, credentialName)
		if !isGiven {
			missingInputs.Credentials = append(missingInputs.Credentials, credentialName)
		}
	}
	for _, parameterName := range neededInputs.Parameters {
		_, isGiven := installation.Parameters[parameterName]
		if !isGiven {
			missingInputs.Parameters = append(missingInputs.Parameters, parameterName)
		}
	}
	return missingInputs
}
