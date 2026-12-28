package installer

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"slices"

	"github.com/compose-spec/compose-go/v2/types"

	"github.com/sntns/nemo/next/pkg/contract"
	"github.com/sntns/nemo/next/pkg/status"
)

// readConfigContents reads the content of each config. It is in the variable of a
// parameter or of a credential, or in a file of the bundle. The action
// io.cnab.status may run without the credentials: the content is then left out.
func (operation Operation) readConfigContents(composeProject *types.Project) error {
	variables, err := operation.buildVariablesWithCredentials()
	if err != nil {
		return err
	}
	for _, configKey := range slices.Sorted(maps.Keys(composeProject.Configs)) {
		config := composeProject.Configs[configKey]
		if bool(config.External) || config.Content != "" {
			continue
		}
		if config.Environment != "" {
			value, ok := variables[config.Environment]
			if !ok {
				if operation.Action == status.Action {
					continue
				}
				return fmt.Errorf("configs.%s: variable %s has no value: it must be a parameter or a credential that is provided", configKey, config.Environment)
			}
			config.Content = value
			config.Environment = ""
			composeProject.Configs[configKey] = config
			continue
		}
		if config.File == "" {
			return fmt.Errorf("configs.%s: content, environment or file is required", configKey)
		}
		content, err := operation.container.readFile(config.File)
		if operation.hasNoImage && errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return fmt.Errorf("configs.%s: %w", configKey, err)
		}
		config.Content = string(content)
		config.File = ""
		composeProject.Configs[configKey] = config
	}
	return nil
}

// readSecretContents reads the content of each secret. It is in the variable of a
// parameter or of a credential, or in a file of the bundle. The action
// io.cnab.status may run without the credentials: the content is then left out.
func (operation Operation) readSecretContents(composeProject *types.Project) error {
	variables, err := operation.buildVariablesWithCredentials()
	if err != nil {
		return err
	}
	for _, secretKey := range slices.Sorted(maps.Keys(composeProject.Secrets)) {
		secret := composeProject.Secrets[secretKey]
		if bool(secret.External) || secret.Content != "" {
			continue
		}
		if secret.Environment != "" {
			value, ok := variables[secret.Environment]
			if !ok {
				if operation.Action == status.Action {
					continue
				}
				return fmt.Errorf("secrets.%s: variable %s has no value: it must be a parameter or a credential that is provided", secretKey, secret.Environment)
			}
			secret.Content = value
			secret.Environment = ""
			composeProject.Secrets[secretKey] = secret
			continue
		}
		if secret.File == "" {
			return fmt.Errorf("secrets.%s: content, environment or file is required", secretKey)
		}
		content, err := operation.container.readFile(secret.File)
		if operation.hasNoImage && errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return fmt.Errorf("secrets.%s: %w", secretKey, err)
		}
		secret.Content = string(content)
		secret.File = ""
		composeProject.Secrets[secretKey] = secret
	}
	return nil
}

// buildVariablesWithCredentials returns the variables of buildVariables, those
// of the credentials, and those of the credentials that the override of the
// manifest uses.
func (operation Operation) buildVariablesWithCredentials() (types.Mapping, error) {
	variables, err := operation.buildVariables()
	if err != nil {
		return nil, err
	}
	for credentialName, value := range operation.Credentials {
		variableName := operation.Bundle.Credentials[credentialName].EnvironmentVariable
		if variableName != "" {
			variables[variableName] = value
		}
	}
	overrideCredentials := operation.Credentials[contract.CredentialOverride]
	if overrideCredentials == "" {
		return variables, nil
	}
	var overrideVariables map[string]string
	if err := json.Unmarshal([]byte(overrideCredentials), &overrideVariables); err != nil {
		// The error is not shown, because it may contain a credential.
		return nil, fmt.Errorf("credential %s is not a JSON object of strings", contract.CredentialOverride)
	}
	maps.Copy(variables, overrideVariables)
	return variables, nil
}
