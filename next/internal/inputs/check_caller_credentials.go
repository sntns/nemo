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

// CheckCallerCredentials refuses the credentials given to the command that none of
// these bundles declares. installationNames are the installations that the command
// names, or none for the whole stack.
func (r Resolver) CheckCallerCredentials(stackRecords *records.StackRecords, installationNames []string, bundleSets ...map[string]load.RenderedBundle) errdefs.Diagnostics {
	var declaredCredentials []string
	for _, bundles := range bundleSets {
		for _, installationName := range slices.Sorted(maps.Keys(bundles)) {
			declaredCredentials = append(declaredCredentials, listDeclaredCredentials(bundles[installationName].Bundle)...)
		}
	}

	var problems errdefs.Diagnostics
	for _, credential := range r.CallerInputs.Credentials {
		if slices.Contains(declaredCredentials, credential.Name) {
			continue
		}
		detail := didyoumean.FormatSuggestion(credential.Name, declaredCredentials)
		if len(installationNames) == 0 {
			problem := errdefs.NewErrorDiagnostic(r.Manifest.Name, errdefs.ErrInvalid, "credential %s, given to this command, is not declared by any bundle", credential.Name)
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
			if slices.Contains(listDeclaredCredentials(bundle), credential.Name) {
				otherInstallations = append(otherInstallations, installationName)
			}
		}
		if len(otherInstallations) > 0 {
			detail = fmt.Sprintf("Credential %s is declared by %s, which this command does not name.", credential.Name, strings.Join(otherInstallations, ", "))
		}
		problem := errdefs.NewErrorDiagnostic(r.Manifest.Name, errdefs.ErrInvalid, "credential %s, given to this command, is not declared by %s", credential.Name, strings.Join(installationNames, ", "))
		problems = append(problems, problem.WithDetail(detail))
	}
	return problems
}
