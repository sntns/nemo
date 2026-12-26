package inputs

import (
	"encoding/json"
	"maps"
	"slices"

	"github.com/sntns/nemo/next/pkg/contract"
)

// BuildEnvironmentAndFiles returns the inputs where the bundle.json wants them: in the
// environment of the installer, and in its files, by their path.
func (r ResolvedInputs) BuildEnvironmentAndFiles() (map[string]string, map[string][]byte) {
	document := r.Bundle.Document
	environment := map[string]string{}
	files := map[string][]byte{}

	for _, parameterName := range slices.Sorted(maps.Keys(document.Parameters)) {
		destination := document.Parameters[parameterName].Destination
		if destination == nil {
			continue
		}
		var value []byte
		plainText, isPlain := r.Parameters[parameterName]
		secret, isSecret := r.SecretParameters[parameterName]
		switch {
		case isPlain:
			value = []byte(plainText)
		case isSecret:
			value = secret.Bytes()
		default:
			continue
		}
		if destination.EnvironmentVariable != "" {
			environment[destination.EnvironmentVariable] = string(value)
		}
		if destination.Path != "" {
			files[destination.Path] = value
		}
	}

	for _, credentialName := range slices.Sorted(maps.Keys(document.Credentials)) {
		secret, isGiven := r.Credentials[credentialName]
		if !isGiven {
			continue
		}
		location := document.Credentials[credentialName].Location
		if location.EnvironmentVariable != "" {
			environment[location.EnvironmentVariable] = string(secret.Bytes())
		}
		if location.Path != "" {
			files[location.Path] = secret.Bytes()
		}
	}

	// The credentials that the override adds have no place of their own: gill is given
	// them together, in one credential.
	overrideValues := map[string]string{}
	for credentialName, variable := range r.Bundle.OverrideCredentials {
		secret, isGiven := r.Credentials[credentialName]
		if isGiven {
			overrideValues[variable] = string(secret.Bytes())
		}
	}
	if len(overrideValues) > 0 {
		overrideJSON, _ := json.Marshal(overrideValues) //nolint:errcheck // it is a map of texts
		location := document.Credentials[contract.CredentialOverride].Location
		if location.EnvironmentVariable != "" {
			environment[location.EnvironmentVariable] = string(overrideJSON)
		}
		if location.Path != "" {
			files[location.Path] = overrideJSON
		}
	}
	return environment, files
}
