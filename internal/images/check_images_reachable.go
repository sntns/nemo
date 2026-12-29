package images

import (
	"maps"
	"slices"
	"strings"

	"github.com/sntns/nemo/internal/load"
	"github.com/sntns/nemo/pkg/errdefs"
)

// CheckImagesReachable refuses a bundle whose images are in an OCI layout, which only this
// computer can read, if the target or the driver has to pull one of them.
func (l Loader) CheckImagesReachable(installationName string, bundle load.Bundle) errdefs.Diagnostics {
	copyRemedy := errdefs.Remedy{
		Code:          errdefs.RemedyCopyBundle,
		Installation:  installationName,
		BundleAddress: bundle.Address,
	}

	if l.InstallersRunOutsideTarget && strings.HasPrefix(l.InstallerImage(bundle), load.LayoutPrefix) {
		problem := errdefs.NewErrorDiagnostic(installationName, errdefs.ErrPrecondition, "the installer does not run on the target, but its image is only in %s", bundle.Repository)
		if bundle.DeployedImages != nil {
			return errdefs.Diagnostics{
				problem.WithDetail("Set installer.driver to the driver that installed the bundle, which runs the installer on the target."),
			}
		}
		return errdefs.Diagnostics{
			problem.WithDetail("Copy the bundle to a registry that the driver can pull from, with nemo bundle copy.").WithRemedy(copyRemedy),
		}
	}

	if strings.HasPrefix(bundle.InstallerImage(), load.LayoutPrefix) {
		problem := errdefs.NewErrorDiagnostic(installationName, errdefs.ErrPrecondition, "the target pulls the images of the bundle, but they are only in %s", bundle.Repository)
		return errdefs.Diagnostics{
			problem.WithDetail("Set target.images to load, so that nemo loads the images. Or copy the bundle to a registry that the target can pull from, with nemo bundle copy.").WithRemedy(copyRemedy),
		}
	}

	for _, bundleImageName := range slices.Sorted(maps.Keys(bundle.Images)) {
		if strings.HasPrefix(bundle.Images[bundleImageName], load.LayoutPrefix) {
			problem := errdefs.NewErrorDiagnostic(installationName, errdefs.ErrPrecondition, "image %s is only in %s, and nemo cannot load it for this installer", bundleImageName, bundle.Repository)
			return errdefs.Diagnostics{
				problem.WithDetail("The installer does not use the Docker of the target. Copy the bundle to a registry that the installer can pull from, with nemo bundle copy.").WithRemedy(copyRemedy),
			}
		}
	}
	return nil
}
