package manifest

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/cnabio/cnab-go/secrets/host"
)

// resolvePaths makes the paths of the manifest absolute, because nemo may save
// a copy in another folder. It leaves Records as it is written, for Validate.
//
// Only Decode calls it. The Terraform provider builds a Manifest without Decode,
// and Terraform reads the paths from the current folder. This is why
// BundleAddress and RecordsLocation also make their path absolute.
func (m *Manifest) resolvePaths() error {
	if m.Target.TLS != nil {
		if m.Target.TLS.CA != nil {
			*m.Target.TLS.CA = resolveSourcePath(*m.Target.TLS.CA, m.BaseDirectory)
		}
		if m.Target.TLS.Cert != nil {
			*m.Target.TLS.Cert = resolveSourcePath(*m.Target.TLS.Cert, m.BaseDirectory)
		}
		if m.Target.TLS.Key != nil {
			*m.Target.TLS.Key = resolveSourcePath(*m.Target.TLS.Key, m.BaseDirectory)
		}
	}
	for name, settings := range m.Target.Settings {
		resolvedSettings, err := resolveSettingsPaths(settings, m.BaseDirectory)
		if err != nil {
			return fmt.Errorf("target.%s: %w", name, err)
		}
		m.Target.Settings[name] = resolvedSettings
	}

	m.Remote = MakeAddressAbsolute(m.Remote, m.BaseDirectory)

	for name, settings := range m.Installer.Settings {
		resolvedSettings, err := resolveSettingsPaths(settings, m.BaseDirectory)
		if err != nil {
			return fmt.Errorf("installer.%s: %w", name, err)
		}
		m.Installer.Settings[name] = resolvedSettings
	}

	for _, parameter := range m.Parameters {
		if parameter.Source != nil {
			*parameter.Source = resolveSourcePath(*parameter.Source, m.BaseDirectory)
		}
	}
	for index, credential := range m.Credentials {
		m.Credentials[index].Source = resolveSourcePath(credential.Source, m.BaseDirectory)
	}

	for index, installation := range m.Installations {
		m.Installations[index].Bundle.File = MakeAddressAbsolute(installation.Bundle.File, m.BaseDirectory)
		for _, parameter := range installation.Parameters {
			if parameter.Source != nil {
				*parameter.Source = resolveSourcePath(*parameter.Source, m.BaseDirectory)
			}
		}
		for credentialIndex, credential := range installation.Credentials {
			installation.Credentials[credentialIndex].Source = resolveSourcePath(credential.Source, m.BaseDirectory)
		}
		if installation.External != nil {
			for outputName, outputSource := range installation.External.Outputs {
				installation.External.Outputs[outputName] = resolveSourcePath(outputSource, m.BaseDirectory)
			}
		}
	}
	return nil
}

// resolveSourcePath makes the path of a source absolute.
func resolveSourcePath(source Source, baseDirectory string) Source {
	if !strings.EqualFold(source.Key, host.SourcePath) {
		return source
	}
	// A path such as $HOME/token is absolute too. It does not change, because
	// the variable is replaced when the source is read.
	if filepath.IsAbs(os.ExpandEnv(source.Value)) {
		return source
	}
	return Source{
		Key:   source.Key,
		Value: filepath.Join(baseDirectory, source.Value),
	}
}

// resolveSettingsPaths makes each {path: FILE} absolute in the settings of an
// orchestrator or of a driver. This package does not know the keys of these
// settings, so it looks everywhere.
func resolveSettingsPaths(settings json.RawMessage, baseDirectory string) (json.RawMessage, error) {
	decoder := json.NewDecoder(bytes.NewReader(settings))
	decoder.UseNumber()
	var document any
	if err := decoder.Decode(&document); err != nil {
		return nil, err
	}
	return json.Marshal(resolveNestedPaths(document, baseDirectory))
}

// resolveNestedPaths returns a value of the settings, with each {path: FILE}
// inside it made absolute. A mapping that also has other keys is not a source.
func resolveNestedPaths(value any, baseDirectory string) any {
	switch value := value.(type) {
	case map[string]any:
		for key, child := range value {
			path, isText := child.(string)
			if len(value) == 1 && isText && strings.EqualFold(key, host.SourcePath) {
				source := Source{
					Key:   key,
					Value: path,
				}
				return map[string]any{key: resolveSourcePath(source, baseDirectory).Value}
			}
			value[key] = resolveNestedPaths(child, baseDirectory)
		}
	case []any:
		for index, child := range value {
			value[index] = resolveNestedPaths(child, baseDirectory)
		}
	}
	return value
}
