package planinput

import (
	"context"
	"encoding/json"
	"io/fs"

	"github.com/sntns/nemo/next/internal/bus"
	"github.com/sntns/nemo/next/internal/inputs"
	"github.com/sntns/nemo/next/pkg/cnab"
	"github.com/sntns/nemo/next/pkg/contract"
	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/installer"
)

// listProjectErrors returns why gill would refuse to deploy an installation. nemo makes the
// checks of gill itself, with the inputs that gill would be given, so that nothing is
// installed if one installation of the stack cannot be.
//
// It returns nothing for a bundle that another tool built, or if the value of an input is
// not known yet: the installer makes its own checks when it runs.
func (b Builder) listProjectErrors(ctx context.Context, resolvedInputs inputs.ResolvedInputs) ([]string, error) {
	bundle := resolvedInputs.Bundle
	_, hasValidator := b.ProjectValidators[b.Manifest.Target.Orchestrator]
	if !hasValidator || !bundle.IsBuiltByNemo() {
		return nil, nil
	}
	if len(resolvedInputs.UnknownParameters) > 0 || len(resolvedInputs.MissingCredentials) > 0 {
		return nil, nil
	}

	// What internal/operation gives to gill. The logins to the registries are left out: no
	// image is pulled.
	environment, files := resolvedInputs.BuildEnvironmentAndFiles()
	environment["CNAB_ACTION"] = resolvedInputs.Action
	environment["CNAB_INSTALLATION_NAME"] = b.Manifest.Name + "/" + resolvedInputs.ManifestInstallation.Name
	files[driver.BundlePath] = bundle.JSON
	installerSettingsJSON, err := json.Marshal(bundle.InstallerSettings)
	if err != nil {
		return nil, err
	}
	files[contract.InstallerSettingsPath] = installerSettingsJSON
	if len(bundle.Images) > 0 {
		relocationMapJSON, err := json.Marshal(bundle.Images)
		if err != nil {
			return nil, err
		}
		files[cnab.RelocationMapPath] = relocationMapJSON
	}

	operation, err := installer.ReadOperation(installer.InvocationContainer{
		LookupEnv: func(key string) (string, bool) {
			value, isSet := environment[key]
			return value, isSet
		},
		ReadFile: func(path string) ([]byte, error) {
			content, exists := files[path]
			if !exists {
				return nil, fs.ErrNotExist
			}
			return content, nil
		},
	})
	if err == nil {
		err = installer.ValidateOperation(ctx, operation, b.ProjectValidators)
	}
	if err == nil {
		return nil, nil
	}

	// Several errors are joined in one. An error may show the value of a parameter.
	projectErrors := []error{err}
	joinedErrors, isJoined := err.(interface{ Unwrap() []error })
	if isJoined {
		projectErrors = joinedErrors.Unwrap()
	}
	var errorTexts []string
	for _, projectError := range projectErrors {
		errorTexts = append(errorTexts, bus.MaskSecrets(projectError.Error(), resolvedInputs.ListSecretValues()))
	}
	return errorTexts, nil
}
