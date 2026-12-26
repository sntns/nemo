package planinput

import (
	"context"
	"maps"
	"slices"

	"github.com/sntns/nemo/next/internal/images"
	"github.com/sntns/nemo/next/internal/load"
	"github.com/sntns/nemo/next/internal/planner"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/records"
)

// addMissingImagesForUp adds to the input of an up the images that nemo has to load and
// that the target does not have: to each installation that is installed or uninstalled,
// and all of them to LoadErrorsByMissingImage. The reasons why nemo cannot load some are
// added to the Problems.
func (b Builder) addMissingImagesForUp(ctx context.Context, manifestBundles load.ManifestBundles, installedBundles load.InstalledBundles, input *planner.Input) error {
	uninstalledNames := slices.Sorted(maps.Keys(installedBundles.Bundles))
	for _, installationName := range uninstalledNames {
		input.Problems = append(input.Problems, b.ImageLoader.CheckImagesReachable(installationName, installedBundles.Bundles[installationName].Bundle)...)
	}

	requiredImages := map[string][]string{}
	imageSourcesByName := map[string][]string{}
	mustLoadDeployedImages := false
	for _, installationName := range slices.Sorted(maps.Keys(manifestBundles.Installations)) {
		bundle := manifestBundles.Installations[installationName].Bundle.Bundle
		if bundle.ImageSources != nil && bundle.MustAccessTarget() {
			mustLoadDeployedImages = true
		}
		for _, targetImageName := range b.ImageLoader.ListRequiredImages(bundle, records.ActionInstall) {
			if bundle.ImageSources[targetImageName] == "" {
				input.Problems = append(input.Problems, errdefs.NewErrorDiagnostic(installationName, errdefs.ErrPrecondition, "image %s has no digest in the bundle, and nemo can only load images with a digest", targetImageName))
				continue
			}
			requiredImages[installationName] = append(requiredImages[installationName], targetImageName)
			imageSourcesByName[targetImageName] = images.ListImageSources(targetImageName, manifestBundles.Bundles, installedBundles.Bundles)
		}
	}
	for _, installationName := range uninstalledNames {
		bundle := installedBundles.Bundles[installationName].Bundle
		if images.HasImageAddressChanged(bundle) {
			hasInstallerImage, err := b.ImageLoader.HasInstallerImage(ctx, bundle)
			if err != nil {
				return err
			}
			if hasInstallerImage {
				continue // the target has it, maybe under the name of the last run
			}
		}
		for _, targetImageName := range b.ImageLoader.ListRequiredImages(bundle, records.ActionUninstall) {
			if bundle.ImageSources[targetImageName] == "" {
				input.Problems = append(input.Problems, errdefs.NewErrorDiagnostic(installationName, errdefs.ErrPrecondition, "image %s has no digest in the bundle, and nemo can only load images with a digest", targetImageName))
				continue
			}
			requiredImages[installationName] = append(requiredImages[installationName], targetImageName)
			imageSourcesByName[targetImageName] = images.ListImageSources(targetImageName, manifestBundles.Bundles, installedBundles.Bundles)
		}
	}
	if len(imageSourcesByName) == 0 {
		return nil
	}

	unsupportedProblems := b.ImageLoader.CheckLoadSupported(b.Manifest.Target.Orchestrator)
	if len(unsupportedProblems) > 0 {
		input.Problems = append(input.Problems, unsupportedProblems...)
		return nil
	}
	if mustLoadDeployedImages {
		machine, err := b.ImageLoader.TargetImageLoader.GetMachine(ctx)
		if err != nil {
			return err
		}
		if machine.OtherMachineCount > 0 {
			input.Problems = append(input.Problems, errdefs.NewErrorDiagnostic("target.images", errdefs.ErrUnsupported, "load only sends images to one machine, but this target has %d and a service may run on any of them", machine.OtherMachineCount+1).
				WithDetail("Copy the bundles to a registry that all the machines can pull from, with nemo bundle copy."))
			return nil
		}
	}

	observeStep := event.Event{
		Action:   event.ActionObserve,
		Resource: "images",
	}
	err := event.RunStep(b.Events, observeStep, func() error {
		var err error
		input.LoadErrorsByMissingImage, err = b.ImageLoader.FindMissingImages(ctx, imageSourcesByName)
		return err
	})
	if err != nil {
		return err
	}
	for i, desiredInstallation := range input.Desired {
		_, isBound := manifestBundles.Installations[desiredInstallation.Name]
		if isBound && !desiredInstallation.Ignored {
			input.Desired[i].MissingImages = selectMissingImages(requiredImages[desiredInstallation.Name], input.LoadErrorsByMissingImage)
		}
	}
	for installationName, uninstallInput := range input.Uninstalls {
		uninstallInput.MissingImages = selectMissingImages(requiredImages[installationName], input.LoadErrorsByMissingImage)
		input.Uninstalls[installationName] = uninstallInput
	}
	return nil
}

// addMissingImagesForDown adds to the input of a down the images that nemo has to load
// and that the target does not have: to each installation that is uninstalled, and all
// of them to LoadErrorsByMissingImage. The reasons why nemo cannot load some are added to
// the Problems.
func (b Builder) addMissingImagesForDown(ctx context.Context, installedBundles load.InstalledBundles, input *planner.Input) error {
	uninstalledNames := slices.Sorted(maps.Keys(installedBundles.Bundles))
	for _, installationName := range uninstalledNames {
		input.Problems = append(input.Problems, b.ImageLoader.CheckImagesReachable(installationName, installedBundles.Bundles[installationName].Bundle)...)
	}

	requiredImages := map[string][]string{}
	imageSourcesByName := map[string][]string{}
	for _, installationName := range uninstalledNames {
		bundle := installedBundles.Bundles[installationName].Bundle
		if images.HasImageAddressChanged(bundle) {
			hasInstallerImage, err := b.ImageLoader.HasInstallerImage(ctx, bundle)
			if err != nil {
				return err
			}
			if hasInstallerImage {
				continue // the target has it, maybe under the name of the last run
			}
		}
		for _, targetImageName := range b.ImageLoader.ListRequiredImages(bundle, records.ActionUninstall) {
			if bundle.ImageSources[targetImageName] == "" {
				input.Problems = append(input.Problems, errdefs.NewErrorDiagnostic(installationName, errdefs.ErrPrecondition, "image %s has no digest in the bundle, and nemo can only load images with a digest", targetImageName))
				continue
			}
			requiredImages[installationName] = append(requiredImages[installationName], targetImageName)
			imageSourcesByName[targetImageName] = images.ListImageSources(targetImageName, installedBundles.Bundles)
		}
	}
	if len(imageSourcesByName) == 0 {
		return nil
	}

	unsupportedProblems := b.ImageLoader.CheckLoadSupported(b.Manifest.Target.Orchestrator)
	if len(unsupportedProblems) > 0 {
		input.Problems = append(input.Problems, unsupportedProblems...)
		return nil
	}

	observeStep := event.Event{
		Action:   event.ActionObserve,
		Resource: "images",
	}
	err := event.RunStep(b.Events, observeStep, func() error {
		var err error
		input.LoadErrorsByMissingImage, err = b.ImageLoader.FindMissingImages(ctx, imageSourcesByName)
		return err
	})
	if err != nil {
		return err
	}
	for installationName, uninstallInput := range input.Uninstalls {
		uninstallInput.MissingImages = selectMissingImages(requiredImages[installationName], input.LoadErrorsByMissingImage)
		input.Uninstalls[installationName] = uninstallInput
	}
	return nil
}

// selectMissingImages returns the images of an installation that the target does not
// have.
func selectMissingImages(requiredImages []string, loadErrorsByMissingImage map[string]error) []string {
	var missingImages []string
	for _, targetImageName := range requiredImages {
		_, isMissing := loadErrorsByMissingImage[targetImageName]
		if isMissing {
			missingImages = append(missingImages, targetImageName)
		}
	}
	return missingImages
}
