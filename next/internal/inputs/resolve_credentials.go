package inputs

import (
	"maps"
	"slices"
	"unicode/utf8"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/plan"
	"github.com/sntns/nemo/next/pkg/records"
)

// resolveCredentials reads the credentials that the action takes, and finds what the
// records keep of each.
func (r Resolver) resolveCredentials(resolvedInputs *ResolvedInputs, previousCredentials map[string]records.InputValue) errdefs.Diagnostics {
	document := resolvedInputs.Bundle.Document
	installationName := resolvedInputs.ManifestInstallation.Name
	var problems errdefs.Diagnostics
	for _, credentialName := range slices.Sorted(maps.Keys(document.Credentials)) {
		credential := document.Credentials[credentialName]
		if !isAppliedTo(credential.ApplyTo, resolvedInputs.Action) {
			// The records keep the credentials that only the install takes.
			previousCredential, isRecorded := previousCredentials[credentialName]
			if isRecorded && resolvedInputs.Action == string(plan.ActionUpgrade) {
				resolvedInputs.RecordedInputs.Credentials[credentialName] = previousCredential
			}
			continue
		}

		givenCredential, isGiven := findCredential(resolvedInputs.ManifestInstallation.Credentials, credentialName)
		if !isGiven {
			if credential.Required {
				resolvedInputs.MissingCredentials = append(resolvedInputs.MissingCredentials, credentialName)
			}
			continue
		}
		value, err := r.Sources.Resolve(givenCredential.Source.Key, givenCredential.Source.Value)
		if err != nil {
			problems = append(problems, errdefs.NewErrorDiagnostic(installationName, errdefs.ErrInvalid, "credential %s: %v", credentialName, err))
			continue
		}
		// gill is given these in a JSON, which would replace the bytes that are no text.
		_, isReadByOverride := resolvedInputs.Bundle.OverrideCredentials[credentialName]
		if isReadByOverride && !utf8.ValidString(value) {
			problems = append(problems, errdefs.NewErrorDiagnostic(installationName, errdefs.ErrInvalid, "credential %s is not valid UTF-8 text, which an override requires", credentialName))
			continue
		}

		resolvedInputs.Credentials[credentialName] = Secret{value: []byte(value)}
		resolvedInputs.RecordedInputs.Credentials[credentialName] = records.NewSensitiveInput([]byte(value), givenCredential.Version, previousCredentials[credentialName])
	}
	return problems
}
