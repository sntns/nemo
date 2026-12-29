package planinput

import (
	"fmt"

	"github.com/sntns/nemo/internal/inputs"
	"github.com/sntns/nemo/internal/load"
	"github.com/sntns/nemo/internal/planner"
	"github.com/sntns/nemo/pkg/records"
)

// readUninstallInput reads what the uninstall of an installation needs. It is empty
// if its recorded bundle cannot be read.
func (b Builder) readUninstallInput(stackRecords *records.StackRecords, installationName string, installedBundles load.InstalledBundles) (planner.UninstallInput, error) {
	installedBundle, ok := installedBundles.Bundles[installationName]
	if !ok {
		return planner.UninstallInput{}, nil
	}
	unrecordedInputs := inputs.ListUnrecordedInputs(installedBundle.Bundle, stackRecords.Installations[installationName].Inputs, records.ActionUninstall)
	uninstallInput := planner.UninstallInput{
		ServiceNames:  installedBundle.ServiceNames,
		MissingInputs: b.InputResolver.ListMissingInputs(unrecordedInputs, installationName),
		OutputSources: inputs.ListOutputSources(installedBundle.Document, b.InputResolver.CallerInputs.MergeIntoInstallation(b.Manifest, installationName), records.ActionUninstall),
	}
	if len(uninstallInput.MissingInputs.Credentials) > 0 || len(uninstallInput.MissingInputs.Parameters) > 0 {
		return uninstallInput, nil
	}

	installation, err := b.InputResolver.RestoreInstallation(stackRecords, installationName, installedBundle)
	if err != nil {
		return uninstallInput, fmt.Errorf("%s: %w", installationName, err)
	}
	resolvedInputs, err := b.InputResolver.ResolveInputs(stackRecords, installation, records.ActionUninstall)
	if err != nil {
		return uninstallInput, err
	}
	uninstallInput.DependencySources = resolvedInputs.DependencySources
	uninstallInput.UnknownParameters = resolvedInputs.UnknownParameters
	uninstallInput.InvalidOutputs = resolvedInputs.InvalidOutputs
	uninstallInput.ParametersDigest = planner.DigestParameters(resolvedInputs.RecordedInputs.Parameters, resolvedInputs.DependencySources)
	return uninstallInput, nil
}
