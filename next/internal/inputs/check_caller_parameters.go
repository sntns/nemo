package inputs

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/sntns/nemo/next/internal/didyoumean"
	"github.com/sntns/nemo/next/internal/load"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/records"
)

// CheckCallerParameters refuses the parameters given to the command that none of these
// bundles declares. installationNames are the installations that the command names,
// or none for the whole stack.
func (r Resolver) CheckCallerParameters(stackRecords *records.StackRecords, installationNames []string, bundleSets ...map[string]load.RenderedBundle) errdefs.Diagnostics {
	var declaredParameters []string
	for _, bundles := range bundleSets {
		for _, installationName := range slices.Sorted(maps.Keys(bundles)) {
			declaredParameters = append(declaredParameters, listDeclaredParameters(bundles[installationName].Bundle)...)
		}
	}

	var problems errdefs.Diagnostics
	for _, parameterName := range slices.Sorted(maps.Keys(r.CallerInputs.Parameters)) {
		if slices.Contains(declaredParameters, parameterName) {
			continue
		}
		detail := didyoumean.FormatSuggestion(parameterName, declaredParameters)
		if len(installationNames) == 0 {
			problem := errdefs.NewErrorDiagnostic(r.Manifest.Name, errdefs.ErrInvalid, "parameter %s, given to this command, is not declared by any bundle", parameterName)
			problems = append(problems, problem.WithDetail(detail))
			continue
		}

		// The command may have been meant for another installation.
		var otherInstallations []string
		for _, installationName := range slices.Sorted(maps.Keys(stackRecords.ListPresentVersions())) {
			bundle, err := load.LoadRecordedBundle(stackRecords, stackRecords.Installations[installationName].Bundle)
			if err != nil {
				continue
			}
			if slices.Contains(listDeclaredParameters(bundle), parameterName) {
				otherInstallations = append(otherInstallations, installationName)
			}
		}
		if len(otherInstallations) > 0 {
			detail = fmt.Sprintf("Parameter %s is declared by %s, which this command does not name.", parameterName, strings.Join(otherInstallations, ", "))
		}
		problem := errdefs.NewErrorDiagnostic(r.Manifest.Name, errdefs.ErrInvalid, "parameter %s, given to this command, is not declared by %s", parameterName, strings.Join(installationNames, ", "))
		problems = append(problems, problem.WithDetail(detail))
	}
	return problems
}
