package images

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/sntns/nemo/next/internal/load"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/plan"
)

// ResolveImageNames returns the names that a run of a bundle uses for the images:
//   - relocationMap is the relocation map of CNAB: the name that the target has for each
//     image, by bundleImageName;
//   - loadedInstallerImage is the name that the target runs the image of the installer by.
//     It is empty if the driver has to pull this image.
//
// The error is errdefs.ErrNotFound if nemo has to load the image of the installer, and the
// target does not have it.
func (l Loader) ResolveImageNames(ctx context.Context, bundle load.Bundle) (relocationMap map[string]string, loadedInstallerImage string, err error) {
	mustLoadImages := bundle.ImageSources != nil

	// The target pulls the images, from the same address as at the last run.
	if !mustLoadImages && !HasImageAddressChanged(bundle) {
		return bundle.Images, "", nil
	}

	// The target cannot say which images it has.
	if l.TargetImageLoader == nil {
		if mustLoadImages && !l.InstallersRunOutsideTarget {
			return nil, "", errdefs.Errorf(errdefs.ErrUnsupported, "image %s was loaded by nemo, but loading images is not supported on this target", bundle.InstallerImage())
		}
		return bundle.Images, "", nil
	}

	// Find the images that the target has. If their address changed, the target may have
	// them under the names of the last run.
	targetImageNames := slices.Collect(maps.Keys(bundle.ImageSources))
	if HasImageAddressChanged(bundle) {
		currentAndFormerNames := slices.Collect(maps.Values(bundle.Images))
		currentAndFormerNames = slices.AppendSeq(currentAndFormerNames, maps.Values(bundle.DeployedImages))
		for _, currentOrFormerName := range currentAndFormerNames {
			// The address of an image in an OCI layout is not a name on the target.
			if !strings.HasPrefix(currentOrFormerName, load.LayoutPrefix) {
				targetImageNames = append(targetImageNames, currentOrFormerName)
			}
		}
	}
	runNamesByImageName, err := l.TargetImageLoader.FindImages(ctx, targetImageNames)
	if err != nil {
		return nil, "", err
	}

	// An image that the target does not have keeps its name: the target pulls it.
	relocationMap = map[string]string{}
	for bundleImageName, targetImageName := range bundle.Images {
		deployedImageName := bundle.DeployedImages[bundleImageName]
		relocationMap[bundleImageName] = cmp.Or(runNamesByImageName[deployedImageName], runNamesByImageName[targetImageName], targetImageName)
	}

	// The image of the installer
	if l.InstallersRunOutsideTarget {
		relocationMap[bundle.InstallerImageName()] = l.InstallerImage(bundle)
		return relocationMap, "", nil
	}
	deployedInstallerImage := bundle.DeployedImages[bundle.InstallerImageName()]
	loadedInstallerImage = cmp.Or(runNamesByImageName[deployedInstallerImage], runNamesByImageName[bundle.InstallerImage()])
	mustLoadInstaller := bundle.ImageSources[bundle.InstallerImage()] != ""
	if loadedInstallerImage == "" && mustLoadInstaller {
		return nil, "", errdefs.Errorf(errdefs.ErrNotFound, "installer image %s is not on the target", plan.ShortenImageDigest(bundle.InstallerImage()))
	}
	return relocationMap, loadedInstallerImage, nil
}
