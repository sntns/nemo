package images

import (
	"maps"
	"slices"

	"github.com/sntns/nemo/next/internal/load"
)

// ListImageSources returns the places where nemo can read an image. Several bundles may
// have the image, and one of the places may be gone. The places of the first bundles are
// first.
func ListImageSources(targetImageName string, bundleSets ...map[string]load.RenderedBundle) []string {
	var imageSources []string
	for _, bundles := range bundleSets {
		for _, installationName := range slices.Sorted(maps.Keys(bundles)) {
			imageSource := bundles[installationName].ImageSources[targetImageName]
			if imageSource != "" && !slices.Contains(imageSources, imageSource) {
				imageSources = append(imageSources, imageSource)
			}
		}
	}
	return imageSources
}
