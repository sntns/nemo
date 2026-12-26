// Package images puts the images of the bundles on the target when nemo loads them
// there (target.images: load). It finds which images an action needs and which ones
// the target lacks, and loads them.
//
// An image has three names here:
//   - bundleImageName is the name that the bundle.json gives it: shop/api:1.4.0;
//   - targetImageName is the name that the target knows it by, with its digest:
//     shop/api@sha256:4e...;
//   - its run name is the one that the target runs it by: targetImageName, or an image ID.
package images

import (
	"github.com/sntns/nemo/next/pkg/bundle"
	"github.com/sntns/nemo/next/pkg/orchestrator"
)

// Loader loads the images of the bundles on one target.
type Loader struct {
	// TargetImageLoader is nil for a target on which nemo cannot load images, or that
	// no bundle needs.
	TargetImageLoader orchestrator.ImageLoader
	BundleSource      bundle.Source
	// InstallersRunOutsideTarget is true if the installers do not run on the target:
	// their driver pulls their image.
	InstallersRunOutsideTarget bool
}
