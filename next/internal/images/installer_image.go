package images

import (
	"cmp"

	"github.com/sntns/nemo/next/internal/load"
)

// InstallerImage returns the image that the driver of an installer runs. A driver that
// runs its installers outside the target pulls it from where nemo reads it.
func (l Loader) InstallerImage(bundle load.Bundle) string {
	if l.InstallersRunOutsideTarget {
		imageSource := bundle.ImageSources[bundle.InstallerImage()]
		return cmp.Or(imageSource, bundle.InstallerImage())
	}
	return bundle.InstallerImage()
}
