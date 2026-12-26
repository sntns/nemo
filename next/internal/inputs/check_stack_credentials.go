package inputs

import (
	"maps"
	"slices"

	"github.com/sntns/nemo/next/internal/didyoumean"
	"github.com/sntns/nemo/next/internal/load"
	"github.com/sntns/nemo/next/pkg/errdefs"
)

// CheckStackCredentials refuses the credentials that the manifest gives the whole
// stack and that none of these bundles declares.
func (r Resolver) CheckStackCredentials(bundleSets ...map[string]load.RenderedBundle) errdefs.Diagnostics {
	var declaredCredentials []string
	for _, bundles := range bundleSets {
		for _, installationName := range slices.Sorted(maps.Keys(bundles)) {
			declaredCredentials = append(declaredCredentials, listDeclaredCredentials(bundles[installationName].Bundle)...)
		}
	}

	var problems errdefs.Diagnostics
	for _, credential := range r.Manifest.Credentials {
		if slices.Contains(declaredCredentials, credential.Name) {
			continue
		}
		problem := errdefs.NewErrorDiagnostic(r.Manifest.Name, errdefs.ErrInvalid, "credential %s, given to the whole stack, is not declared by any bundle", credential.Name)
		problems = append(problems, problem.WithDetail(didyoumean.FormatSuggestion(credential.Name, declaredCredentials)))
	}
	return problems
}
