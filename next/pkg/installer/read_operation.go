package installer

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"slices"
	"strings"

	"github.com/cnabio/cnab-go/bundle"

	"github.com/sntns/nemo/next/pkg/cnab"
	"github.com/sntns/nemo/next/pkg/contract"
)

const bundlePath = "/cnab/bundle.json"

// ReadOperation reads the action and its inputs in the container, where the CNAB
// runtime put them.
func ReadOperation(container InvocationContainer) (Operation, error) {
	bundleContent, err := container.readFile(bundlePath)
	if err != nil {
		return Operation{}, err
	}
	extendedBundle, err := cnab.UnmarshalBundle(bundleContent)
	if err != nil {
		return Operation{}, fmt.Errorf("%s: %w", bundlePath, err)
	}

	action, _ := container.LookupEnv("CNAB_ACTION")
	if action == "" {
		return Operation{}, errors.New("CNAB_ACTION is not set")
	}

	// nemo and Porter name an installation <stack>/<name>. If one of the two is
	// missing (shop, shop/ or /shop), the other one is the name of the stack, and
	// the installation takes the name of its bundle.
	fullName, _ := container.LookupEnv("CNAB_INSTALLATION_NAME")
	stackName, installationName, _ := strings.Cut(fullName, "/")
	if stackName == "" {
		stackName = installationName
		installationName = ""
	}
	if stackName == "" {
		return Operation{}, errors.New("CNAB_INSTALLATION_NAME is not set")
	}
	if installationName == "" {
		installationName = extendedBundle.Name
	}
	revision, _ := container.LookupEnv("CNAB_REVISION")

	parameters, err := container.readParameters(extendedBundle, action)
	if err != nil {
		return Operation{}, err
	}
	credentials, err := container.readCredentials(extendedBundle, action)
	if err != nil {
		return Operation{}, err
	}
	relocation, err := container.readRelocation()
	if err != nil {
		return Operation{}, err
	}
	settings, err := container.readInstallerSettings()
	if err != nil {
		return Operation{}, err
	}

	return Operation{
		Installation: Installation{
			Stack:    stackName,
			Name:     installationName,
			Bundle:   extendedBundle.Name,
			Version:  extendedBundle.Version,
			Revision: revision,
		},
		Action:      action,
		Bundle:      extendedBundle,
		Parameters:  parameters,
		Credentials: credentials,
		Relocation:  relocation,
		Settings:    settings,
		container:   container,
	}, nil
}

func (container InvocationContainer) readParameters(extendedBundle cnab.ExtendedBundle, action string) (map[string]any, error) {
	parameters := map[string]any{}
	var errs []error
	for _, parameterName := range slices.Sorted(maps.Keys(extendedBundle.Parameters)) {
		parameter := extendedBundle.Parameters[parameterName]
		if !parameter.AppliesTo(action) {
			continue
		}
		definition, ok := extendedBundle.Definitions[parameter.Definition]
		if !ok {
			errs = append(errs, fmt.Errorf("parameter %s: definition %s not found", parameterName, parameter.Definition))
			continue
		}

		text, isGiven, err := container.readLocation(parameter.Destination)
		if err != nil {
			errs = append(errs, fmt.Errorf("parameter %s: %w", parameterName, err))
			continue
		}
		// Porter passes an empty text for a parameter that has no value.
		if text == "" && definition.Type != "string" {
			isGiven = false
		}

		_, hasSingleType := definition.Type.(string)
		if isGiven && !hasSingleType {
			// It has several types, or none. Only its text is used, in the variables of the
			// compose document.
			parameters[parameterName] = text
		} else if isGiven {
			value, err := definition.ConvertValue(text)
			if err != nil {
				errs = append(errs, fmt.Errorf("parameter %s: %w", parameterName, err))
				continue
			}
			parameters[parameterName] = value
		} else if definition.Default != nil {
			parameters[parameterName] = definition.Default
		} else if parameter.Required {
			errs = append(errs, fmt.Errorf("parameter %s is required for %s but was not provided", parameterName, action))
		}
	}
	return parameters, errors.Join(errs...)
}

func (container InvocationContainer) readCredentials(extendedBundle cnab.ExtendedBundle, action string) (map[string]string, error) {
	credentials := map[string]string{}
	var errs []error
	for _, credentialName := range slices.Sorted(maps.Keys(extendedBundle.Credentials)) {
		credential := extendedBundle.Credentials[credentialName]
		if !credential.AppliesTo(action) {
			continue
		}

		value, isGiven, err := container.readLocation(&credential.Location)
		if err != nil {
			errs = append(errs, fmt.Errorf("credential %s: %w", credentialName, err))
			continue
		}

		if isGiven {
			credentials[credentialName] = value
		} else if credential.Required {
			errs = append(errs, fmt.Errorf("credential %s is required for %s but was not provided", credentialName, action))
		}
	}
	return credentials, errors.Join(errs...)
}

// readRelocation returns nil if the images were not copied: there is no file
// then.
func (container InvocationContainer) readRelocation() (map[string]string, error) {
	content, err := container.readFile(cnab.RelocationMapPath)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var relocation map[string]string
	if err := json.Unmarshal(content, &relocation); err != nil {
		return nil, fmt.Errorf("%s: %w", cnab.RelocationMapPath, err)
	}
	return relocation, nil
}

// readInstallerSettings returns empty settings if gill runs without nemo: there
// is no file then.
func (container InvocationContainer) readInstallerSettings() (contract.InstallerSettings, error) {
	content, err := container.readFile(contract.InstallerSettingsPath)
	if errors.Is(err, fs.ErrNotExist) {
		return contract.InstallerSettings{}, nil
	}
	if err != nil {
		return contract.InstallerSettings{}, err
	}
	var settings contract.InstallerSettings
	if err := json.Unmarshal(content, &settings); err != nil {
		return contract.InstallerSettings{}, fmt.Errorf("%s: %w", contract.InstallerSettingsPath, err)
	}
	return settings, nil
}

// readLocation reads a value in its environment variable, or in its file if the
// variable is not set. cnab-go writes both.
func (container InvocationContainer) readLocation(location *bundle.Location) (value string, isGiven bool, err error) {
	if location == nil {
		return "", false, nil
	}
	if location.EnvironmentVariable != "" {
		value, ok := container.LookupEnv(location.EnvironmentVariable)
		if ok {
			return value, true, nil
		}
	}
	if location.Path == "" {
		return "", false, nil
	}
	content, err := container.readFile(location.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return string(content), true, nil
}

func (container InvocationContainer) readFile(path string) ([]byte, error) {
	content, err := container.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}
	return content, nil
}
