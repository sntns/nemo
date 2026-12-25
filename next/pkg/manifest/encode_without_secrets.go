package manifest

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/cnabio/cnab-go/secrets/host"
)

var notInVariableName = regexp.MustCompile(`[^A-Z0-9]+`)

// EncodeWithoutSecrets returns the manifest in YAML, without the secrets that
// are written in it, to give it to somebody else. The secrets are each {value:
// TEXT}, and each parameter of Sensitive that is written as a text. Each one is
// replaced with an environment variable named after its place, such as {env:
// SHOP_CREDENTIALS_VENDOR_TOKEN}. A relative path stays relative.
func (m *Manifest) EncodeWithoutSecrets() ([]byte, error) {
	data, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	var sharedManifest Manifest
	if err := json.Unmarshal(data, &sharedManifest); err != nil {
		return nil, err
	}
	sharedManifest.SchemaVersion = SchemaVersion

	var document any
	if err := json.Unmarshal(data, &document); err != nil {
		return nil, err
	}
	replacer := secretReplacer{
		stackName:     m.Name,
		usedVariables: map[string]bool{},
	}
	replacer.addUsedVariables(document)

	if sharedManifest.Target.TLS != nil {
		tls := sharedManifest.Target.TLS
		if tls.CA != nil {
			*tls.CA = replacer.replaceSource(*tls.CA, "target.tls.ca")
		}
		if tls.Cert != nil {
			*tls.Cert = replacer.replaceSource(*tls.Cert, "target.tls.cert")
		}
		if tls.Key != nil {
			*tls.Key = replacer.replaceSource(*tls.Key, "target.tls.key")
		}
	}
	for _, name := range slices.Sorted(maps.Keys(sharedManifest.Target.Settings)) {
		settings, err := replacer.replaceSettings(sharedManifest.Target.Settings[name], "target."+name)
		if err != nil {
			return nil, fmt.Errorf("target.%s: %w", name, err)
		}
		sharedManifest.Target.Settings[name] = settings
	}

	for _, name := range slices.Sorted(maps.Keys(sharedManifest.Installer.Settings)) {
		settings, err := replacer.replaceSettings(sharedManifest.Installer.Settings[name], "installer."+name)
		if err != nil {
			return nil, fmt.Errorf("installer.%s: %w", name, err)
		}
		sharedManifest.Installer.Settings[name] = settings
	}

	// A parameter of the stack is a secret if it is one for an installation.
	var sensitiveNames []string
	for _, installation := range sharedManifest.Installations {
		sensitiveNames = append(sensitiveNames, installation.Sensitive...)
	}
	for _, name := range slices.Sorted(maps.Keys(sharedManifest.Parameters)) {
		isSensitive := slices.Contains(sensitiveNames, name)
		sharedManifest.Parameters[name] = replacer.replaceParameter(sharedManifest.Parameters[name], isSensitive, "parameters."+name)
	}
	for index, credential := range sharedManifest.Credentials {
		sharedManifest.Credentials[index].Source = replacer.replaceSource(credential.Source, "credentials."+credential.Name)
	}

	for _, installation := range sharedManifest.Installations {
		for _, name := range slices.Sorted(maps.Keys(installation.Parameters)) {
			isSensitive := slices.Contains(installation.Sensitive, name)
			installation.Parameters[name] = replacer.replaceParameter(installation.Parameters[name], isSensitive, installation.Name+".parameters."+name)
		}
		for index, credential := range installation.Credentials {
			installation.Credentials[index].Source = replacer.replaceSource(credential.Source, installation.Name+".credentials."+credential.Name)
		}
		if installation.External != nil {
			for _, name := range slices.Sorted(maps.Keys(installation.External.Outputs)) {
				installation.External.Outputs[name] = replacer.replaceSource(installation.External.Outputs[name], installation.Name+".external.outputs."+name)
			}
		}
	}
	return sharedManifest.marshalYAML()
}

// secretReplacer replaces the secrets of a manifest with environment variables.
type secretReplacer struct {
	stackName string
	// usedVariables has the variables that the manifest reads. Two places never
	// have the same variable, because they may have different secrets.
	usedVariables map[string]bool
}

// addUsedVariables adds the variable of each {env: VARIABLE} of a document.
func (r secretReplacer) addUsedVariables(value any) {
	switch value := value.(type) {
	case map[string]any:
		for key, child := range value {
			variable, isText := child.(string)
			if len(value) == 1 && isText && strings.EqualFold(key, host.SourceEnv) {
				r.usedVariables[variable] = true
				return
			}
			r.addUsedVariables(child)
		}
	case []any:
		for _, child := range value {
			r.addUsedVariables(child)
		}
	}
}

// newVariable returns the name of a variable for the secret at a place. If the
// name is already used, it ends with a number: SHOP_API_TOKEN_2.
func (r secretReplacer) newVariable(place string) string {
	name := notInVariableName.ReplaceAllString(strings.ToUpper(r.stackName+" "+place), "_")
	variable := name
	for number := 2; r.usedVariables[variable]; number++ {
		variable = fmt.Sprintf("%s_%d", name, number)
	}
	r.usedVariables[variable] = true
	return variable
}

// replaceSource replaces {value: TEXT} with {env: VARIABLE}.
func (r secretReplacer) replaceSource(source Source, place string) Source {
	if !strings.EqualFold(source.Key, host.SourceValue) {
		return source
	}
	return Source{
		Key:   host.SourceEnv,
		Value: r.newVariable(place),
	}
}

// replaceParameter replaces {value: TEXT} with {env: VARIABLE}, and also a text
// if the parameter is sensitive.
func (r secretReplacer) replaceParameter(parameter Value, isSensitive bool, place string) Value {
	if parameter.Source != nil {
		source := r.replaceSource(*parameter.Source, place)
		return Value{Source: &source}
	}
	if isSensitive {
		return NewSourceValue(host.SourceEnv, r.newVariable(place))
	}
	return parameter
}

// replaceSettings replaces each {value: TEXT} with {env: VARIABLE} in the
// settings of an orchestrator or of a driver. This package does not know the
// keys of these settings, so it looks everywhere.
func (r secretReplacer) replaceSettings(settings json.RawMessage, place string) (json.RawMessage, error) {
	decoder := json.NewDecoder(bytes.NewReader(settings))
	decoder.UseNumber()
	var document any
	if err := decoder.Decode(&document); err != nil {
		return nil, err
	}
	return json.Marshal(r.replaceNestedSources(document, place))
}

// replaceNestedSources returns a value of the settings, with each {value: TEXT}
// inside it replaced. A mapping that also has other keys is not a source.
func (r secretReplacer) replaceNestedSources(value any, place string) any {
	switch value := value.(type) {
	case map[string]any:
		for _, key := range slices.Sorted(maps.Keys(value)) {
			_, isText := value[key].(string)
			if len(value) == 1 && isText && strings.EqualFold(key, host.SourceValue) {
				return map[string]any{host.SourceEnv: r.newVariable(place)}
			}
			value[key] = r.replaceNestedSources(value[key], place+"."+key)
		}
	case []any:
		for index, child := range value {
			value[index] = r.replaceNestedSources(child, fmt.Sprintf("%s.%d", place, index))
		}
	}
	return value
}
