package planinput

import (
	"context"
	"maps"
	"slices"

	"github.com/sntns/nemo/internal/load"
	"github.com/sntns/nemo/internal/planner"
	"github.com/sntns/nemo/pkg/errdefs"
	"github.com/sntns/nemo/pkg/event"
	"github.com/sntns/nemo/pkg/plan"
	"github.com/sntns/nemo/pkg/records"
	"github.com/sntns/nemo/pkg/target"
)

// BuildDownInput builds the input of planner.PlanDown. It returns the bundles to
// uninstall too. What is wrong with the stack is in the Problems of the input.
func (b Builder) BuildDownInput(ctx context.Context, request plan.Request, stackRecords *records.StackRecords) (planner.Input, load.InstalledBundles, error) {
	// Installations to uninstall
	uninstalledNames := planner.ListInstallationsToUninstallForDown(request, stackRecords)
	installedBundles := b.BundleLoader.LoadInstalledBundles(stackRecords, uninstalledNames)
	problems := slices.Clone(installedBundles.Problems)
	uninstallInputs := map[string]planner.UninstallInput{}
	for _, installationName := range uninstalledNames {
		uninstallInput, err := b.readUninstallInput(stackRecords, installationName, installedBundles)
		if err != nil {
			problems = append(problems, errdefs.AsDiagnostics(err)...)
		}
		uninstallInputs[installationName] = uninstallInput
	}

	// Inputs that no bundle takes. A down only warns about them: an earlier down that did
	// not end may have uninstalled the bundle that took the input. If a bundle could not be
	// read, it may take the input: nothing is checked.
	warnings := slices.Clone(b.Warnings)
	if len(installedBundles.Problems) == 0 && len(installedBundles.Bundles) > 0 {
		for _, unusedParameter := range b.InputResolver.CheckCallerParameters(stackRecords, request.Installations, installedBundles.Bundles) {
			unusedParameter.Severity = errdefs.SeverityWarning
			unusedParameter.Kind = nil
			warnings = append(warnings, unusedParameter)
		}
		for _, unusedCredential := range b.InputResolver.CheckCallerCredentials(stackRecords, request.Installations, installedBundles.Bundles) {
			unusedCredential.Severity = errdefs.SeverityWarning
			unusedCredential.Kind = nil
			warnings = append(warnings, unusedCredential)
		}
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

		// The linter exhaustruct refuses an input with a field left out. The first four are
		// set below, and only an up has the others.
		LoadErrorsByMissingImage: nil,
		Networks:                 nil,
		RemovableVolumes:         nil,
		Images:                   nil,
		Desired:                  nil,
		Volumes:                  nil,
		Statuses:                 nil,
	}

	// Images that the target does not have
	if err := b.addMissingImagesForDown(ctx, installedBundles, &input); err != nil {
		return planner.Input{}, load.InstalledBundles{}, err
	}

	// Networks. nemo creates them only on a target that has both managers.
	if b.NetworkManager != nil && b.VolumeManager != nil {
		observeStep := event.Event{
			Action:   event.ActionObserve,
			Resource: "target:" + b.Manifest.Target.Orchestrator,
		}
		err := event.RunStep(b.Events, observeStep, func() error {
			return b.inspectDownNetworks(ctx, &input, b.listHandedOverNetworks(installedBundles.Bundles))
		})
		if err != nil {
			return planner.Input{}, load.InstalledBundles{}, err
		}
	}

	// Volumes to remove
	if request.RemoveVolumes && b.VolumeManager != nil {
		removableVolumes, err := b.VolumeManager.ListVolumes(ctx)
		if err != nil {
			return planner.Input{}, load.InstalledBundles{}, err
		}
		handedOverVolumes := b.listHandedOverVolumes(installedBundles.Bundles)
		input.RemovableVolumes = slices.DeleteFunc(removableVolumes, func(volume target.VolumeSummary) bool {
			return slices.Contains(handedOverVolumes, volume.Name)
		})
	}

	// Images to remove
	if request.RemoveImages {
		input.Images = map[string][]string{}
		for _, installationName := range slices.Sorted(maps.Keys(stackRecords.Installations)) {
			recordedInstallation := stackRecords.Installations[installationName]
			if recordedInstallation.Bundle.Digest == "" {
				continue
			}
			bundle, err := load.LoadRecordedBundle(stackRecords, recordedInstallation.Bundle)
			if err != nil {
				input.Problems = append(input.Problems, errdefs.NewErrorDiagnostic(installationName, err, "listing the images to remove: %v", err))
				continue
			}
			// A bundle that does not access the target has no image there.
			if !bundle.MustAccessTarget() {
				continue
			}
			imageNames := slices.AppendSeq(bundle.ListImages(), maps.Values(recordedInstallation.PreviousImages))
			slices.Sort(imageNames)
			input.Images[installationName] = slices.Compact(imageNames)
		}
		if b.ImageRemover == nil && len(input.Images) > 0 {
			input.Problems = append(input.Problems, errdefs.NewErrorDiagnostic(b.Manifest.Name, errdefs.ErrUnsupported, "removing images is not supported on a %s target", b.TargetID.Kind).
				WithRemedy(errdefs.Remedy{Code: errdefs.RemedyKeepImages}))
		}
	}
	return input, installedBundles, nil
}
