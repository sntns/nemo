package command

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/cnabio/cnab-go/secrets/host"
	"github.com/spf13/pflag"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/manifest"
)

// InputOptions are the flags that give parameters and credentials to bundles.
type InputOptions struct {
	parameters  []string
	credentials []string
}

// AddFlags adds --param and --credential.
func (o *InputOptions) AddFlags(flags *pflag.FlagSet) {
	flags.StringArrayVar(&o.parameters, "param", nil, "a parameter of the bundles, `NAME=VALUE`; it overrides the manifest (repeatable)")
	flags.StringArrayVar(&o.credentials, "credential", nil, "a credential of the bundles, `NAME=SOURCE`, where SOURCE is env:VARIABLE, path:FILE or command:COMMAND; it overrides the manifest (repeatable)")
}

// ParseCallerInputs returns the inputs of this command. They are not saved.
func (o *InputOptions) ParseCallerInputs() (manifest.CallerInputs, error) {
	parameters, err := o.ParseParameters()
	if err != nil {
		return manifest.CallerInputs{}, err
	}
	credentials, err := o.ParseCredentials()
	if err != nil {
		return manifest.CallerInputs{}, err
	}
	return manifest.CallerInputs{Parameters: parameters, Credentials: credentials}, nil
}

// ParseParameters returns the parameters by name.
func (o *InputOptions) ParseParameters() (map[string]manifest.Value, error) {
	parameters := make(map[string]manifest.Value, len(o.parameters))
	for _, parameter := range o.parameters {
		name, value, ok := strings.Cut(parameter, "=")
		if !ok || name == "" {
			return nil, errdefs.Errorf(errdefs.ErrInvalid, "invalid --param %s: expected NAME=VALUE", parameter)
		}
		parameters[name] = manifest.NewLiteralValue(value)
	}
	return parameters, nil
}

// ParseCredentials returns the sources of the credentials. Its errors do not
// repeat the source, which is the secret itself when the user made a mistake.
func (o *InputOptions) ParseCredentials() ([]manifest.Credential, error) {
	var credentials []manifest.Credential
	for _, credential := range o.credentials {
		name, source, ok := strings.Cut(credential, "=")
		if !ok || name == "" {
			return nil, errdefs.Errorf(errdefs.ErrInvalid, "invalid --credential: expected NAME=env:VARIABLE, NAME=path:FILE or NAME=command:COMMAND")
		}
		sourceKey, sourceValue, ok := strings.Cut(source, ":")
		sourceKey = strings.TrimSpace(sourceKey)
		sourceValue = strings.TrimSpace(sourceValue)
		if !ok || sourceValue == "" {
			return nil, errdefs.Errorf(errdefs.ErrInvalid, "invalid --credential %[1]s: expected %[1]s=env:VARIABLE, %[1]s=path:FILE or %[1]s=command:COMMAND", name)
		}
		// The manifest may be saved, then read from another folder.
		if strings.EqualFold(sourceKey, host.SourcePath) && !manifest.IsAbsolutePath(os.ExpandEnv(sourceValue)) {
			absolutePath, err := filepath.Abs(sourceValue)
			if err != nil {
				return nil, err
			}
			sourceValue = absolutePath
		}
		credentials = append(credentials, manifest.Credential{
			Name: name,
			Source: manifest.Source{
				Key:   sourceKey,
				Value: sourceValue,
			},
		})
	}
	return credentials, nil
}
