package images

import (
	"slices"

	"github.com/sntns/nemo/next/internal/load"
	"github.com/sntns/nemo/next/pkg/records"
)

// ListRequiredImages returns the images that the target needs for an action of a bundle,
// and that nemo loads there: that of the installer and, for an install or an upgrade,
// those that the bundle deploys. An image without a digest is in the list, so that the
// caller refuses it: nemo cannot load it.
func (l Loader) ListRequiredImages(bundle load.Bundle, action string) []string {
	if bundle.ImageSources == nil {
		return nil
	}
	var requiredImages []string
	if !l.InstallersRunOutsideTarget && !isInstallerPulled(bundle) {
		requiredImages = append(requiredImages, bundle.InstallerImage())
	}
	if records.IsInstallOrUpgrade(action) && bundle.MustAccessTarget() {
		// The first image is that of the installer.
		deployedImages := bundle.ListImages()[1:]
		requiredImages = append(requiredImages, deployedImages...)
	}
	slices.Sort(requiredImages)
	return slices.Compact(requiredImages)
}
