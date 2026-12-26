package images

import (
	"maps"

	"github.com/sntns/nemo/next/internal/load"
)

// HasImageAddressChanged returns true if the images of an installed bundle have another
// address since its last run, because the bundle was copied to another registry. The
// target may then have the images under their former names.
func HasImageAddressChanged(bundle load.Bundle) bool {
	return bundle.DeployedImages != nil && !maps.Equal(bundle.DeployedImages, bundle.Images)
}
