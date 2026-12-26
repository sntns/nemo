package operation

import (
	"context"
	"encoding/json"
	"strconv"

	"github.com/sntns/nemo/next/internal/inputs"
	"github.com/sntns/nemo/next/pkg/cnab"
	"github.com/sntns/nemo/next/pkg/contract"
	"github.com/sntns/nemo/next/pkg/driver"
)

// BuildOperation returns the operation of an action with its resolved inputs.
// forceRecreate asks gill to recreate the services even if nothing changed.
func (b Builder) BuildOperation(ctx context.Context, resolvedInputs inputs.ResolvedInputs, forceRecreate bool) (driver.Operation, error) {
	installationName := resolvedInputs.ManifestInstallation.Name
	bundle := resolvedInputs.Bundle
	runID := b.NewRunID()

	registryLogins, access, err := b.ReadAndMaskRunSecrets(runID, resolvedInputs, bundle.Bundle, installationName, resolvedInputs.Action)
	if err != nil {
		return driver.Operation{}, err
	}
	if len(registryLogins) > 0 {
		registryLoginsJSON, err := json.Marshal(registryLogins)
		if err != nil {
			return driver.Operation{}, err
		}
		resolvedInputs.SecretParameters[contract.ParameterRegistryAuth] = inputs.NewSecret(registryLoginsJSON)
	}

	environment, files := resolvedInputs.BuildEnvironmentAndFiles()
	environment["CNAB_ACTION"] = resolvedInputs.Action
	environment["CNAB_INSTALLATION_NAME"] = b.Manifest.Name + "/" + installationName
	environment["CNAB_BUNDLE_NAME"] = bundle.Document.Name
	environment["CNAB_BUNDLE_VERSION"] = bundle.Document.Version
	environment["CNAB_REVISION"] = runID
	if bundle.IsBuiltByNemo() {
		environment[contract.VersionEnv] = strconv.Itoa(contract.Version)
		installerSettings := bundle.InstallerSettings
		installerSettings.ForceRecreate = forceRecreate
		installerSettingsJSON, err := json.Marshal(installerSettings)
		if err != nil {
			return driver.Operation{}, err
		}
		files[contract.InstallerSettingsPath] = installerSettingsJSON
	}

	relocationMap, loadedInstallerImage, err := b.ImageLoader.ResolveImageNames(ctx, bundle.Bundle)
	if err != nil {
		return driver.Operation{}, err
	}
	if len(relocationMap) > 0 {
		relocationMapJSON, err := json.Marshal(relocationMap)
		if err != nil {
			return driver.Operation{}, err
		}
		files[cnab.RelocationMapPath] = relocationMapJSON
	}

	return driver.Operation{
		RunReference: driver.RunReference{
			Stack:        b.Manifest.Name,
			Installation: installationName,
			RunID:        runID,
			Target:       b.TargetID,
		},
		Action:        resolvedInputs.Action,
		Modifies:      bundle.IsModifyingAction(resolvedInputs.Action),
		PreviousRunID: b.PreviousRunIDs[installationName],
		Deadline:      b.Manifest.Installer.EffectiveDeadline(),
		Image:         b.ImageLoader.InstallerImage(bundle.Bundle),
		LoadedImage:   loadedInstallerImage,
		Bundle:        bundle.JSON,
		Environment:   environment,
		Files:         files,
		Outputs:       bundle.ListOutputPaths(resolvedInputs.Action),
		Access:        access,
	}, nil
}
