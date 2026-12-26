package images

import (
	"strings"

	"github.com/sntns/nemo/next/internal/load"
)

// isInstallerPulled returns true if the driver pulls the image of the installer, though
// nemo loads the other images of the bundle. It is so for a bundle that was installed
// with a driver that runs its installers outside the target.
func isInstallerPulled(bundle load.Bundle) bool {
	installerImage := bundle.InstallerImage()
	hasImageSource := bundle.ImageSources[installerImage] != ""
	hasDigest := strings.Contains(installerImage, "@")
	return !hasImageSource && hasDigest
}
