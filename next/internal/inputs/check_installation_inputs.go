package inputs

import (
	"maps"
	"slices"

	"github.com/sntns/nemo/next/internal/didyoumean"
	"github.com/sntns/nemo/next/internal/load"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/manifest"
)

// CheckInstallationInputs refuses what the manifest gives an installation and that its
// bundle does not declare.
func (r Resolver) CheckInstallationInputs(installation manifest.Installation, bundle load.Bundle) errdefs.Diagnostics {
	declaredParameters := listDeclaredParameters(bundle)
	declaredCredentials := listDeclaredCredentials(bundle)
	var problems errdefs.Diagnostics

	for _, parameterName := range slices.Sorted(maps.Keys(installation.Parameters)) {
		if bundle.IsReservedInput(parameterName) {
			problems = append(problems, errdefs.NewErrorDiagnostic(installation.Name, errdefs.ErrInvalid, "parameter %s is reserved for nemo and cannot be given", parameterName))
			continue
		}
		if !slices.Contains(declaredParameters, parameterName) {
			problem := errdefs.NewErrorDiagnostic(installation.Name, errdefs.ErrInvalid, "parameter %s is not declared by bundle %s", parameterName, bundle.Reference())
			problems = append(problems, problem.WithDetail(didyoumean.FormatSuggestion(parameterName, declaredParameters)))
		}
	}

	for _, credential := range installation.Credentials {
		if bundle.IsReservedInput(credential.Name) {
			problems = append(problems, errdefs.NewErrorDiagnostic(installation.Name, errdefs.ErrInvalid, "credential %s is reserved for nemo and cannot be given", credential.Name))
			continue
		}
		if !slices.Contains(declaredCredentials, credential.Name) {
			problem := errdefs.NewErrorDiagnostic(installation.Name, errdefs.ErrInvalid, "credential %s is not declared by bundle %s", credential.Name, bundle.Reference())
			problems = append(problems, problem.WithDetail(didyoumean.FormatSuggestion(credential.Name, declaredCredentials)))
		}
	}

	for _, parameterName := range installation.Sensitive {
		_, isGivenToInstallation := installation.Parameters[parameterName]
		// The whole stack may be given a parameter that this bundle does not take.
		_, isGivenToStack := r.Manifest.Parameters[parameterName]
		if isGivenToInstallation || isGivenToStack || slices.Contains(declaredParameters, parameterName) {
			continue
		}
		problem := errdefs.NewErrorDiagnostic(installation.Name, errdefs.ErrInvalid, "sensitive parameter %s is not declared by bundle %s", parameterName, bundle.Reference())
		problems = append(problems, problem.WithDetail(didyoumean.FormatSuggestion(parameterName, declaredParameters)))
	}
	return problems
}

// listDeclaredParameters returns the names of the parameters that a bundle takes,
// without nemo's own.
func listDeclaredParameters(bundle load.Bundle) []string {
	var parameterNames []string
	for _, parameterName := range slices.Sorted(maps.Keys(bundle.Document.Parameters)) {
		if !bundle.IsReservedInput(parameterName) {
			parameterNames = append(parameterNames, parameterName)
		}
	}
	return parameterNames
}

// listDeclaredCredentials returns the names of the credentials that a bundle takes,
// without nemo's own.
func listDeclaredCredentials(bundle load.Bundle) []string {
	var credentialNames []string
	for _, credentialName := range slices.Sorted(maps.Keys(bundle.Document.Credentials)) {
		if !bundle.IsReservedInput(credentialName) {
			credentialNames = append(credentialNames, credentialName)
		}
	}
	return credentialNames
}
