// Package cnab reads the bundle.json of any CNAB bundle, and writes the
// extensions of those that nemo builds.
package cnab

import "github.com/cnabio/cnab-go/bundle"

// ExtendedBundle is a valid bundle, with the content of the extensions that nemo
// knows. NewBundle and UnmarshalBundle make it.
type ExtendedBundle struct {
	bundle.Bundle

	// Each of these is nil if the bundle does not have the extension.
	Docker           *Docker
	Dependencies     *Dependencies
	Compose          *Compose
	ParameterSources *ParameterSources
	OutputValues     *OutputValues
}

// IsSensitiveParameter reports whether the definition of the parameter is
// writeOnly: its value must not be shown (cnab-spec 101, Definitions).
func (b ExtendedBundle) IsSensitiveParameter(parameterName string) bool {
	parameter, ok := b.Parameters[parameterName]
	if !ok {
		return false
	}
	schema, ok := b.Definitions[parameter.Definition]
	if !ok {
		return false
	}
	return schema.WriteOnly != nil && *schema.WriteOnly
}
