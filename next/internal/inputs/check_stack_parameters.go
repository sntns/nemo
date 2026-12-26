package inputs

import (
	"maps"
	"slices"

	"github.com/sntns/nemo/next/internal/didyoumean"
	"github.com/sntns/nemo/next/internal/load"
	"github.com/sntns/nemo/next/pkg/errdefs"
)

// CheckStackParameters refuses the parameters that the manifest gives the whole stack
// and that none of these bundles declares.
func (r Resolver) CheckStackParameters(bundleSets ...map[string]load.RenderedBundle) errdefs.Diagnostics {
	var declaredParameters []string
	for _, bundles := range bundleSets {
		for _, installationName := range slices.Sorted(maps.Keys(bundles)) {
			declaredParameters = append(declaredParameters, listDeclaredParameters(bundles[installationName].Bundle)...)
		}
	}

	var problems errdefs.Diagnostics
	for _, parameterName := range slices.Sorted(maps.Keys(r.Manifest.Parameters)) {
		if slices.Contains(declaredParameters, parameterName) {
			continue
		}
		problem := errdefs.NewErrorDiagnostic(r.Manifest.Name, errdefs.ErrInvalid, "parameter %s, given to the whole stack, is not declared by any bundle", parameterName)
		problems = append(problems, problem.WithDetail(didyoumean.FormatSuggestion(parameterName, declaredParameters)))
	}
	return problems
}
