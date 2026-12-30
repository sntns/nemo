package planinput

import (
	"context"
	"maps"
	"slices"

	"github.com/sntns/nemo/internal/inputs"
	"github.com/sntns/nemo/internal/load"
	"github.com/sntns/nemo/internal/planner"
	"github.com/sntns/nemo/pkg/errdefs"
	"github.com/sntns/nemo/pkg/event"
	"github.com/sntns/nemo/pkg/plan"
	"github.com/sntns/nemo/pkg/records"
)

// BuildUpInput builds the input of planner.PlanUp, without the statuses: its
// installations say which ones to ask for. It returns the bundles to uninstall too.
// What is wrong with the stack is in the Problems of the input.
func (b Builder) BuildUpInput(ctx context.Context, request plan.Request, stackRecords *records.StackRecords, manifestBundles load.ManifestBundles) (planner.Input, load.InstalledBundles, error) {
	problems := slices.Clone(manifestBundles.Problems)
	problems = append(problems, manifestBundles.CheckDependencyVersions(stackRecords)...)

	// Installations of the manifest, with the networks and the volumes that they declare
	var desiredInstallations []planner.DesiredInstallation
	var declaredNetworks []planner.Network
	var declaredVolumes []planner.Volume
	for _, installation := range b.Manifest.Installations {
		renderedBundle, isLoaded := manifestBundles.Bundles[installation.Name]
		if isLoaded {
			problems = append(problems, b.InputResolver.CheckInstallationInputs(installation, renderedBundle.Bundle)...)
			declaredNetworks = addDeclaredNetworks(declaredNetworks, installation.Name, renderedBundle.Networks)
			declaredVolumes = addDeclaredVolumes(declaredVolumes, installation.Name, renderedBundle.Volumes)
		}

		// It is external, the command does not name it, or a problem says what is wrong with
		// its bundle: the plan does not act on it.
		boundInstallation, isBound := manifestBundles.Installations[installation.Name]
		if !isBound {
			ignoredInstallation := planner.DesiredInstallation{
				Name:     installation.Name,
				External: installation.External != nil,
				Ignored:  true,
			}
			if stackRecords.Installations[installation.Name].IsPresent() {
				// It keeps what it declared when it was installed, if its bundle can be read.
				installedBundle := b.BundleLoader.LoadInstalledBundles(stackRecords, []string{installation.Name}).Bundles[installation.Name]
				ignoredInstallation.ServiceNames = installedBundle.ServiceNames
				ignoredInstallation.UnnamedNetworks = installedBundle.UnnamedNetworks
				ignoredInstallation.UnnamedVolumes = installedBundle.UnnamedVolumes
			}
			desiredInstallations = append(desiredInstallations, ignoredInstallation)
			continue
		}

		desiredInstallation, err := b.resolveDesiredInstallation(ctx, stackRecords, boundInstallation)
		if err != nil {
			problems = append(problems, errdefs.AsDiagnostics(err)...)
			desiredInstallation = planner.DesiredInstallation{
				Name:    installation.Name,
				Ignored: true,
			}
		}
		desiredInstallations = append(desiredInstallations, desiredInstallation)
	}

	// Installations to uninstall
	var uninstalledNames []string
	for _, installation := range planner.ListInstallationsToUninstallForUp(request, b.Manifest.DisplayName(), desiredInstallations, stackRecords) {
		uninstalledNames = append(uninstalledNames, installation.Name)
	}
	installedBundles := b.BundleLoader.LoadInstalledBundles(stackRecords, uninstalledNames)
	problems = append(problems, installedBundles.Problems...)
	uninstallInputs := map[string]planner.UninstallInput{}
	for _, installationName := range uninstalledNames {
		uninstallInput, err := b.readUninstallInput(stackRecords, installationName, installedBundles)
		if err != nil {
			problems = append(problems, errdefs.AsDiagnostics(err)...)
		}
		uninstallInputs[installationName] = uninstallInput
	}

	// Inputs that no bundle takes. An input of the command is refused. An input that the
	// manifest gives to the whole stack is only a warning. If a bundle could not be read, it
	// may take the input: nothing is checked.
	warnings := slices.Concat(b.Warnings, manifestBundles.Warnings)
	isEveryBundleRead := len(installedBundles.Problems) == 0
	for _, installation := range b.Manifest.Installations {
		if installation.External != nil {
			continue
		}
		if len(request.Installations) > 0 && !slices.Contains(request.Installations, installation.Name) {
			continue
		}
		_, isLoaded := manifestBundles.Bundles[installation.Name]
		if !isLoaded {
			isEveryBundleRead = false
		}
	}
	if isEveryBundleRead {
		problems = append(problems, b.InputResolver.CheckCallerParameters(stackRecords, request.Installations, manifestBundles.Bundles, installedBundles.Bundles)...)
		problems = append(problems, b.InputResolver.CheckCallerCredentials(stackRecords, request.Installations, manifestBundles.Bundles, installedBundles.Bundles)...)
	}
	if isEveryBundleRead && len(request.Installations) == 0 {
		for _, unusedParameter := range b.InputResolver.CheckStackParameters(manifestBundles.Bundles, installedBundles.Bundles) {
			unusedParameter.Severity = errdefs.SeverityWarning
			unusedParameter.Kind = nil
			warnings = append(warnings, unusedParameter)
		}
		for _, unusedCredential := range b.InputResolver.CheckStackCredentials(manifestBundles.Bundles, installedBundles.Bundles) {
			unusedCredential.Severity = errdefs.SeverityWarning
			unusedCredential.Kind = nil
			warnings = append(warnings, unusedCredential)
		}
		warnings = append(warnings, b.listUnusedNetworks(manifestBundles.Bundles)...)
		warnings = append(warnings, b.listUnusedVolumes(manifestBundles.Bundles)...)
	}

	// Dependencies, as the manifest has them now
	manifestDependencies := map[string][]string{}
	var externalInstallations []string
	for _, installation := range b.Manifest.Installations {
		manifestDependencies[installation.Name] = slices.Sorted(maps.Values(installation.Dependencies))
		if installation.External != nil {
			externalInstallations = append(externalInstallations, installation.Name)
		}
	}

	input := planner.Input{
		Stack:                       b.Manifest.Name,
		ManifestName:                b.Manifest.DisplayName(),
		Request:                     request,
		Desired:                     desiredInstallations,
		ManifestDependencies:        manifestDependencies,
		ExternalInstallations:       externalInstallations,
		Uninstalls:                  uninstallInputs,
		Records:                     stackRecords,
		Target:                      b.TargetID,
		Address:                     b.Address,
		InstallerSupport:            b.InstallerSupport,
		InstallationsWithServices:   b.InstallationsWithServices,
		ServicesWithoutInstallation: b.ServicesWithoutInstallation,
		RunningInstallers:           b.RunningInstallers,
		Problems:                    problems,
		Warnings:                    warnings,
		Notes:                       b.Notes,

		// The linter exhaustruct refuses an input with a field left out. The first three
		// are read from the target below, the caller reads the statuses, and only a down
		// has the others.
		LoadErrorsByMissingImage: nil,
		Networks:                 nil,
		Volumes:                  nil,
		Statuses:                 nil,
		RemovableVolumes:         nil,
		Images:                   nil,
	}

	// Images that the target does not have
	if err := b.addMissingImagesForUp(ctx, manifestBundles, installedBundles, &input); err != nil {
		return planner.Input{}, load.InstalledBundles{}, err
	}

	// Networks and volumes. nemo creates them only on a target that has both managers: on
	// any other, the plan has none, and CheckInstallerSupport refuses the bundles that
	// nemo built.
	if b.NetworkManager == nil || b.VolumeManager == nil {
		return input, installedBundles, nil
	}
	input.Networks = declaredNetworks
	input.Volumes = declaredVolumes
	observeStep := event.Event{
		Action:   event.ActionObserve,
		Resource: "target:" + b.Manifest.Target.Orchestrator,
	}
	err := event.RunStep(b.Events, observeStep, func() error {
		if err := b.inspectUpNetworks(ctx, &input, b.listHandedOverNetworks(manifestBundles.Bundles, installedBundles.Bundles)); err != nil {
			return err
		}
		return b.inspectUpVolumes(ctx, &input)
	})
	if err != nil {
		return planner.Input{}, load.InstalledBundles{}, err
	}
	return input, installedBundles, nil
}

// resolveDesiredInstallation resolves the inputs of an installation of the manifest,
// for the action that an up runs.
func (b Builder) resolveDesiredInstallation(ctx context.Context, stackRecords *records.StackRecords, installation load.Installation) (planner.DesiredInstallation, error) {
	bundle := installation.Bundle
	action := planner.SelectUpAction(stackRecords, installation.ManifestInstallation.Name)
	resolvedInputs, err := b.InputResolver.ResolveInputs(stackRecords, installation, string(action))
	if err != nil {
		return planner.DesiredInstallation{}, err
	}
	projectErrors, err := b.listProjectErrors(ctx, resolvedInputs)
	if err != nil {
		return planner.DesiredInstallation{}, err
	}

	parametersApplyTo := map[string][]string{}
	for parameterName, parameter := range bundle.Document.Parameters {
		parametersApplyTo[parameterName] = parameter.ApplyTo
	}
	credentialsApplyTo := map[string][]string{}
	for credentialName, credential := range bundle.Document.Credentials {
		credentialsApplyTo[credentialName] = credential.ApplyTo
	}
	return planner.DesiredInstallation{
		Name: installation.ManifestInstallation.Name,
		Bundle: plan.BundleRef{
			Address:    bundle.Address,
			Repository: bundle.Repository,
			Version:    bundle.Version,
			Digest:     bundle.Digest,
		},
		Images:                bundle.Images,
		IsBuiltByNemo:         bundle.IsBuiltByNemo(),
		IsDockerRequired:      bundle.IsDockerRequired(),
		LeavesNothingOnTarget: b.InstallerSupport.Docker && !bundle.MustAccessTarget(),
		Parameters:            resolvedInputs.RecordedInputs.Parameters,
		ParametersApplyTo:     parametersApplyTo,
		Credentials:           resolvedInputs.RecordedInputs.Credentials,
		CredentialsApplyTo:    credentialsApplyTo,
		OutputSources:         resolvedInputs.OutputSources,
		DependencySources:     resolvedInputs.DependencySources,
		UnknownParameters:     resolvedInputs.UnknownParameters,
		InvalidOutputs:        resolvedInputs.InvalidOutputs,
		Dependencies:          installation.Dependencies,
		ServiceNames:          bundle.ServiceNames,
		UnnamedNetworks:       bundle.UnnamedNetworks,
		UnnamedVolumes:        bundle.UnnamedVolumes,
		MissingCredentials:    resolvedInputs.MissingCredentials,
		ProjectErrors:         projectErrors,
		SecretNames:           inputs.ListSecretInputs(installation),
	}, nil
}
