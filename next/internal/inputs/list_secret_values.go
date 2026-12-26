package inputs

import "encoding/base64"

// ListSecretValues returns the secret values, for the event bus to mask. A file given in
// base64 is in the list in both forms: its bundle decodes it, and may print it.
func (r ResolvedInputs) ListSecretValues() [][]byte {
	document := r.Bundle.Document
	var secretValues [][]byte
	for parameterName, secret := range r.SecretParameters {
		secretValues = append(secretValues, secret.Bytes())
		definition := document.Definitions[document.Parameters[parameterName].Definition]
		if definition == nil || definition.ContentEncoding != "base64" {
			continue
		}
		content, err := base64.StdEncoding.DecodeString(string(secret.Bytes()))
		if err != nil {
			continue
		}
		secretValues = append(secretValues, content)
	}
	for _, secret := range r.Credentials {
		secretValues = append(secretValues, secret.Bytes())
	}
	return secretValues
}
