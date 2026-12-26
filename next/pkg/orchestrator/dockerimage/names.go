package dockerimage

import (
	"context"
	"fmt"
	"strings"

	"github.com/distribution/reference"
	"github.com/moby/moby/client"

	"github.com/sntns/nemo/next/pkg/errdefs"
)

// loadedTagPrefix starts the tag that nemo gives to an image that it loads:
// nemo-DIGEST-ID. With a tag, Docker keeps the image and the user sees it. The
// older store does not know the digest of a loaded image, so nemo reads it in the
// tag.
const loadedTagPrefix = "nemo-"

// tagDigestLength is the number of characters of the digest in the tag. A tag has
// at most 128 characters.
const tagDigestLength = 32

// buildLoadedTagPrefix returns the full repository of an image and the start of
// the tag that nemo gives it, without the image ID that ends the tag.
func buildLoadedTagPrefix(imageName string) (string, error) {
	namedImage, err := reference.ParseNormalizedNamed(imageName)
	if err != nil {
		return "", errdefs.Errorf(errdefs.ErrInvalid, "image %s has no digest", imageName)
	}
	pinnedImage, ok := namedImage.(reference.Canonical)
	if !ok {
		return "", errdefs.Errorf(errdefs.ErrInvalid, "image %s has no digest", imageName)
	}
	return namedImage.Name() + ":" + loadedTagPrefix + pinnedImage.Digest().Encoded()[:tagDigestLength] + "-", nil
}

// listImageNames returns the names of the images of this Docker. digestNames has
// each name@digest. loadedTags has the image ID of each tag that nemo gave.
func (store *Store) listImageNames(ctx context.Context) (digestNames map[string]bool, loadedTags map[string]string, err error) {
	images, err := store.dockerClient.API().ImageList(ctx, client.ImageListOptions{})
	if err != nil {
		return nil, nil, fmt.Errorf("listing images: %w", err)
	}
	digestNames = map[string]bool{}
	loadedTags = map[string]string{}
	for _, image := range images.Items {
		for _, digestName := range image.RepoDigests {
			digestNames[normalizeImageName(digestName)] = true
		}
		for _, repositoryTag := range image.RepoTags {
			repositoryTag = normalizeImageName(repositoryTag)
			separator := strings.LastIndex(repositoryTag, ":")
			repository := repositoryTag[:separator]
			tag := repositoryTag[separator+1:]
			// The containerd store lists the digest of an image for one of its
			// repositories only. The ID of the image is that digest, so each tag
			// gives one more name@digest.
			digestNames[repository+"@"+image.ID] = true
			if strings.HasPrefix(tag, loadedTagPrefix) {
				loadedTags[repositoryTag] = image.ID
			}
		}
	}
	return digestNames, loadedTags, nil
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
