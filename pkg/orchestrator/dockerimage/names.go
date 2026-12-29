package dockerimage

import (
	"strings"

	"github.com/distribution/reference"

	"github.com/sntns/nemo/pkg/errdefs"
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

// buildTaggedNamePattern returns the pattern of the names that nemo gives to an image
// that it loads, for the filter "reference" of Docker. Docker compares it with the short
// name of an image, such as busybox:1 for docker.io/library/busybox:1.
func buildTaggedNamePattern(imageName string) (string, error) {
	taggedNamePrefix, err := buildTaggedNamePrefix(imageName)
	if err != nil {
		return "", err
	}
	namedImage, err := reference.ParseNormalizedNamed(imageName)
	if err != nil {
		return "", err
	}
	repositoryPattern, err := buildRepositoryPattern(imageName)
	if err != nil {
		return "", err
	}
	return repositoryPattern + strings.TrimPrefix(taggedNamePrefix, namedImage.Name()) + "*", nil
}

// buildRepositoryPattern returns the pattern of all the names that have the repository of
// an image, for the filter "reference" of Docker.
func buildRepositoryPattern(imageName string) (string, error) {
	namedImage, err := reference.ParseNormalizedNamed(imageName)
	if err != nil {
		return "", errdefs.Errorf(errdefs.ErrInvalid, "image %q is not a valid image name: %w", imageName, err)
	}
	// The host of a registry can be an IPv6 address in brackets, which a pattern escapes.
	return strings.ReplaceAll(reference.FamiliarName(namedImage), "[", `\[`), nil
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
