package load

import (
	"maps"
	"regexp"
	"strings"

	"github.com/cnabio/cnab-go/bundle"
	"go.yaml.in/yaml/v3"

	"github.com/sntns/nemo/next/internal/composefile"
	"github.com/sntns/nemo/next/pkg/cnab"
	"github.com/sntns/nemo/next/pkg/contract"
	"github.com/sntns/nemo/next/pkg/errdefs"
)

var variableNamePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// addOverride returns the bundle with the override of an installation, a compose document
// that Render merges into that of the bundle. Each variable that the secrets and the
// configs of the override read, and that the bundle does not fill, becomes a required
// credential: TLS_KEY is tls-key.
func (b Bundle) addOverride(override string) (Bundle, error) {
	document, err := composefile.Parse([]byte(override))
	if err != nil {
		return Bundle{}, errdefs.Errorf(errdefs.ErrInvalid, "override: %w", err)
	}
	if document == nil {
		return b, nil
	}
	_, acceptsOverride := b.Document.Parameters[contract.ParameterOverride]
	if !acceptsOverride || !b.IsBuiltByNemo() || b.Document.Compose == nil {
		return Bundle{}, errdefs.Errorf(errdefs.ErrInvalid, "override: not supported by bundle %s: only the bundles built by nemo accept an override", b.Reference())
	}

	// gill is given the document as nemo parsed it, without its aliases: both read
	// the same.
	overrideText, err := yaml.Marshal(document)
	if err != nil {
		return Bundle{}, errdefs.Errorf(errdefs.ErrInvalid, "override: %w", err)
	}
	b.Override = string(overrideText)
	if err := b.Document.Compose.CheckOverride(b.Override); err != nil {
		return Bundle{}, errdefs.Errorf(errdefs.ErrInvalid, "%w", err)
	}

	overrideVariables, err := cnab.ListOverrideVariables(b.Override)
	if err != nil {
		return Bundle{}, errdefs.Errorf(errdefs.ErrInvalid, "%w", err)
	}
	bundleVariables := b.listParameterVariables()
	for _, credential := range b.Document.Credentials {
		bundleVariables[credential.EnvironmentVariable] = true
	}
	// The map of the bundle that was given stays as it is.
	credentials := maps.Clone(b.Document.Credentials)
	b.OverrideCredentials = map[string]string{}
	for _, variable := range overrideVariables {
		if bundleVariables[variable] {
			continue
		}
		if !variableNamePattern.MatchString(variable) {
			return Bundle{}, errdefs.Errorf(errdefs.ErrInvalid, "override: the environment of a secret or of a config must be the name of a variable, not %q", variable)
		}
		credentialName := strings.ToLower(strings.ReplaceAll(variable, "_", "-"))
		otherVariable, isOverrideCredential := b.OverrideCredentials[credentialName]
		if isOverrideCredential {
			return Bundle{}, errdefs.Errorf(errdefs.ErrInvalid, "override: variables %s and %s would both use credential %s: use only one of them", otherVariable, variable, credentialName)
		}
		bundleCredential, isBundleCredential := credentials[credentialName]
		if isBundleCredential {
			return Bundle{}, errdefs.Errorf(errdefs.ErrInvalid, "override: variable %s would use credential %s, which the bundle already uses for another variable: use variable %s", variable, credentialName, bundleCredential.EnvironmentVariable)
		}
		credentials[credentialName] = bundle.Credential{
			Description: "Used by a secret or a config of the override",
			Required:    true,
			ApplyTo:     []string{cnab.ActionInstall, cnab.ActionUpgrade},
		}
		b.OverrideCredentials[credentialName] = variable
	}
	b.Document.Credentials = credentials
	return b, nil
}

// listParameterVariables returns the variables that the parameters of the bundle
// fill.
func (b Bundle) listParameterVariables() map[string]bool {
	variables := map[string]bool{}
	for _, parameter := range b.Document.Parameters {
		if parameter.Destination != nil && parameter.Destination.EnvironmentVariable != "" {
			variables[parameter.Destination.EnvironmentVariable] = true
		}
	}
	return variables
}
