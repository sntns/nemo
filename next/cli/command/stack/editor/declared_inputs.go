package editor

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/cnabio/cnab-go/bundle/definition"

	"github.com/sntns/nemo/next/pkg/engine"
	"github.com/sntns/nemo/next/pkg/manifest"
)

// reservedParameterPrefix starts the parameters that nemo adds to the bundles that it
// builds, such as nemo-timeout.
const reservedParameterPrefix = "nemo-"

// declaredInput is a parameter or a credential of the stack, as the bundles that declare it
// describe it.
type declaredInput struct {
	name        string
	description string
	// defaultValue is what the bundle uses if nobody gives a value, for a person.
	defaultValue string
	// isSecret is true if a bundle or the manifest says so, and while a bundle that could
	// say so is not read.
	isSecret bool
	schema   *definition.Schema
	// declaredBy are the installations whose bundles declare it.
	declaredBy []string
	// givenBy are the installations that have their own value, which wins over that of the
	// stack.
	givenBy []string
	// missingFor are the installations that require it, and that nobody gives it to.
	missingFor []string
}

// listParameters returns the parameters that the bundles declare, and those of the manifest
// that no bundle declares, by name.
func (d *draft) listParameters() []declaredInput {
	parameters := map[string]*declaredInput{}
	for parameterName := range d.manifest.Parameters {
		parameters[parameterName] = &declaredInput{name: parameterName, isSecret: d.mayBeSecret(parameterName)}
	}

	for _, installation := range d.manifest.Installations {
		bundleInfo := d.findBundle(installation)
		if bundleInfo == nil {
			continue
		}
		for _, bundleParameter := range bundleInfo.Parameters {
			_, isGivenByStack := d.manifest.Parameters[bundleParameter.Name]
			if strings.HasPrefix(bundleParameter.Name, reservedParameterPrefix) && !isGivenByStack {
				continue
			}
			parameter, isKnown := parameters[bundleParameter.Name]
			if !isKnown {
				parameter = &declaredInput{name: bundleParameter.Name, isSecret: d.mayBeSecret(bundleParameter.Name)}
				parameters[bundleParameter.Name] = parameter
			}
			parameter.declaredBy = append(parameter.declaredBy, installation.Name)
			parameter.description = cmp.Or(parameter.description, bundleParameter.Description)
			isSensitive := bundleParameter.Sensitive || slices.Contains(installation.Sensitive, bundleParameter.Name)
			parameter.defaultValue = cmp.Or(parameter.defaultValue, formatDefaultValue(bundleParameter, isSensitive))
			parameter.schema = cmp.Or(parameter.schema, bundleParameter.Schema)
			if isSensitive {
				parameter.isSecret = true
			}

			hasDefault := bundleParameter.DefaultOutput != nil || bundleParameter.Schema != nil && bundleParameter.Schema.Default != nil
			_, isGivenByInstallation := installation.Parameters[bundleParameter.Name]
			if isGivenByInstallation {
				parameter.givenBy = append(parameter.givenBy, installation.Name)
			}
			if isRequiredToInstall(bundleParameter) && !hasDefault && !isGivenByStack && !isGivenByInstallation {
				parameter.missingFor = append(parameter.missingFor, installation.Name)
			}
		}
	}
	return sortInputs(parameters)
}

// mayBeSecret is true for a parameter of the stack that an installation says sensitive, and
// while a bundle that could say it is not read.
func (d *draft) mayBeSecret(parameterName string) bool {
	for _, installation := range d.manifest.Installations {
		if slices.Contains(installation.Sensitive, parameterName) {
			return true
		}
	}
	return !d.areBundlesRead()
}

// listCredentials returns the credentials that the bundles declare, and those of the
// manifest that no bundle declares, by name.
func (d *draft) listCredentials() []declaredInput {
	credentials := map[string]*declaredInput{}
	for _, credential := range d.manifest.Credentials {
		credentials[credential.Name] = &declaredInput{name: credential.Name}
	}

	for _, installation := range d.manifest.Installations {
		bundleInfo := d.findBundle(installation)
		if bundleInfo == nil {
			continue
		}
		for _, bundleCredential := range bundleInfo.Credentials {
			credential, isKnown := credentials[bundleCredential.Name]
			if !isKnown {
				credential = &declaredInput{name: bundleCredential.Name}
				credentials[bundleCredential.Name] = credential
			}
			credential.declaredBy = append(credential.declaredBy, installation.Name)
			credential.description = cmp.Or(credential.description, bundleCredential.Description)

			_, isGivenByStack := findCredential(d.manifest.Credentials, bundleCredential.Name)
			_, isGivenByInstallation := findCredential(installation.Credentials, bundleCredential.Name)
			if isGivenByInstallation {
				credential.givenBy = append(credential.givenBy, installation.Name)
			}
			if isRequiredToInstall(bundleCredential) && !isGivenByStack && !isGivenByInstallation {
				credential.missingFor = append(credential.missingFor, installation.Name)
			}
		}
	}
	return sortInputs(credentials)
}

func (d *draft) findParameter(parameterName string) declaredInput {
	for _, parameter := range d.listParameters() {
		if parameter.name == parameterName {
			return parameter
		}
	}
	return declaredInput{name: parameterName}
}

func (d *draft) findCredential(credentialName string) declaredInput {
	for _, credential := range d.listCredentials() {
		if credential.name == credentialName {
			return credential
		}
	}
	return declaredInput{name: credentialName}
}

func findCredential(credentials []manifest.Credential, credentialName string) (manifest.Credential, bool) {
	index := slices.IndexFunc(credentials, func(credential manifest.Credential) bool { return credential.Name == credentialName })
	if index < 0 {
		return manifest.Credential{}, false
	}
	return credentials[index], true
}

func sortInputs(inputs map[string]*declaredInput) []declaredInput {
	var sortedInputs []declaredInput
	for _, inputName := range slices.Sorted(maps.Keys(inputs)) {
		sortedInputs = append(sortedInputs, *inputs[inputName])
	}
	return sortedInputs
}

// isRequiredToInstall is false for an input that only another action requires: the command
// that runs this action can give it.
func isRequiredToInstall(bundleValue engine.BundleValue) bool {
	isForInstall := len(bundleValue.ApplyTo) == 0 ||
		slices.Contains(bundleValue.ApplyTo, "install") ||
		slices.Contains(bundleValue.ApplyTo, "upgrade")
	return bundleValue.Required && isForInstall
}

func formatDefaultValue(parameter engine.BundleValue, isSensitive bool) string {
	if parameter.DefaultOutput != nil && parameter.DefaultOutput.Dependency != "" {
		return fmt.Sprintf("output %s of %s", parameter.DefaultOutput.Output, parameter.DefaultOutput.Dependency)
	}
	if parameter.DefaultOutput != nil && parameter.Required {
		// The first run of the bundle has no output yet.
		return fmt.Sprintf("output %s of its last run, so give it for the first one", parameter.DefaultOutput.Output)
	}
	if parameter.DefaultOutput != nil {
		return fmt.Sprintf("output %s of its last run", parameter.DefaultOutput.Output)
	}
	// The default of a file is its content in base64.
	if parameter.Schema == nil || parameter.Schema.Default == nil || parameter.Schema.ContentEncoding != "" {
		return ""
	}
	if isSensitive {
		return hiddenValue
	}
	return shortenText(formatValue(parameter.Schema.Default))
}
