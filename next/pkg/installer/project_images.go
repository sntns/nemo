package installer

import (
	"fmt"
	"maps"
	"slices"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/opencontainers/go-digest"

	"github.com/sntns/nemo/next/pkg/cnab"
)

// pinImages gives each service the image to run.
//
// Images copied with the bundle: each service gets the copy of its image. It
// returns an error for an image that the bundle does not declare, because it was
// not copied, and the target may not reach it.
//
// Images not copied: each service gets its image at the digest that the bundle
// declares, so that every machine runs what the bundle was built with. An image
// that the bundle does not declare stays as it is.
func (operation Operation) pinImages(composeProject *types.Project) error {
	imageKeys := map[string]string{}
	for _, imageKey := range slices.Sorted(maps.Keys(operation.Bundle.Images)) {
		reference, err := cnab.ParseOCIReference(operation.Bundle.Images[imageKey].Image)
		if err != nil {
			return fmt.Errorf("images.%s: %w", imageKey, err)
		}
		imageKeys[reference.Named.String()] = imageKey
	}

	for _, serviceName := range slices.Sorted(maps.Keys(composeProject.Services)) {
		serviceConfig := composeProject.Services[serviceName]
		if serviceConfig.Image == "" {
			continue
		}
		reference, err := cnab.ParseOCIReference(serviceConfig.Image)
		if err != nil {
			return fmt.Errorf("services.%s.image: %w", serviceName, err)
		}
		imageKey, isDeclared := imageKeys[reference.Named.String()]

		// Images copied with the bundle
		if len(operation.Relocation) > 0 {
			relocatedImage := ""
			if isDeclared {
				relocatedImage = operation.Relocation[operation.Bundle.Images[imageKey].Image]
			}
			if relocatedImage == "" {
				return fmt.Errorf("services.%s.image: image %s was not copied with the bundle: declare it in the images of the bundle", serviceName, serviceConfig.Image)
			}
			serviceConfig.Image = relocatedImage
			composeProject.Services[serviceName] = serviceConfig
			continue
		}

		// Images not copied
		if !isDeclared || reference.HasDigest() {
			continue
		}
		imageDigest := operation.Bundle.Images[imageKey].Digest
		if imageDigest == "" {
			continue
		}
		pinnedReference, err := reference.WithDigest(digest.Digest(imageDigest))
		if err != nil {
			return fmt.Errorf("images.%s.contentDigest: %w", imageKey, err)
		}
		serviceConfig.Image = pinnedReference.String()
		composeProject.Services[serviceName] = serviceConfig
	}
	return nil
}
