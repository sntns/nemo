package dockerimage

import (
	"github.com/distribution/reference"

	"github.com/sntns/nemo/next/pkg/errdefs"
)

// loadedTagStart starts the tag that nemo gives to an image that it loads:
// nemo-DIGEST-ID. With a tag, Docker keeps the image and the user sees it. The
// older store does not know the digest of a loaded image, so nemo reads it in the
// tag.
const loadedTagStart = "nemo-"

// tagDigestLength is the number of characters of the digest in the tag. A tag has
// at most 128 characters.
const tagDigestLength = 32

// buildTaggedNamePrefix returns the start of the tagged name that nemo gives to an
// image that it loads: REPOSITORY:nemo-DIGEST-. The ID of the image ends the name.
func buildTaggedNamePrefix(imageName string) (string, error) {
	namedImage, err := reference.ParseNormalizedNamed(imageName)
	if err != nil {
		return "", errdefs.Errorf(errdefs.ErrInvalid, "image %q is not a valid image name: %w", imageName, err)
	}
	pinnedImage, ok := namedImage.(reference.Canonical)
	if !ok {
		return "", errdefs.Errorf(errdefs.ErrInvalid, "image %s has no digest", imageName)
	}
	return namedImage.Name() + ":" + loadedTagStart + pinnedImage.Digest().Encoded()[:tagDigestLength] + "-", nil
}

// normalizeImageName returns the full name of an image, such as
// docker.io/library/busybox:1 for busybox:1.
func normalizeImageName(imageName string) string {
	namedImage, err := reference.ParseNormalizedNamed(imageName)
	if err != nil {
		return imageName
	}
	return namedImage.String()
}
