package dockerimage

import (
	"context"
	"fmt"
	"strings"

	"github.com/containerd/platforms"
	"github.com/moby/moby/api/types/image"
	"github.com/moby/moby/client"
)

// FindImages returns the images that this Docker has among imageNames, which are all
// written name@digest. The value for an image is the name by which this Docker runs
// it: name@digest in the containerd store, an image ID in the older one. FindImages
// leaves out an image that the containerd store has for another platform only.
func (store *Store) FindImages(ctx context.Context, imageNames []string) (map[string]string, error) {
	platformName, err := store.GetPlatform(ctx)
	if err != nil {
		return nil, err
	}
	platform, err := platforms.Parse(platformName)
	if err != nil {
		return nil, fmt.Errorf("reading the platform of Docker: %w", err)
	}
	platformMatcher := platforms.Only(platform)
	// Docker reads the content of each image that it lists, which is slow when it has many.
	filters := client.Filters{}
	for _, imageName := range imageNames {
		repositoryPattern, err := buildRepositoryPattern(imageName)
		if err != nil {
			return nil, err
		}
		filters.Add("reference", repositoryPattern)
	}
	images, err := store.dockerClient.API().ImageList(ctx, client.ImageListOptions{
		Manifests: true,
		Filters:   filters,
	})
	if err != nil {
		return nil, fmt.Errorf("listing images: %w", err)
	}

	// digestNames has each name@digest that this Docker has. loadedImageIDs has the
	// image ID of each tagged name that nemo gave.
	digestNames := map[string]bool{}
	loadedImageIDs := map[string]string{}
	for _, foundImage := range images.Items {
		if !hasPlatformContent(foundImage, platformMatcher) {
			continue
		}
		for _, digestName := range foundImage.RepoDigests {
			digestNames[normalizeImageName(digestName)] = true
		}
		for _, repoTag := range foundImage.RepoTags {
			taggedName := normalizeImageName(repoTag)
			separator := strings.LastIndex(taggedName, ":")
			repository := taggedName[:separator]
			tag := taggedName[separator+1:]
			// The containerd store lists the digest of an image for one of its
			// repositories only. The ID of the image is that digest, so each tag
			// gives one more name@digest.
			digestNames[repository+"@"+foundImage.ID] = true
			if strings.HasPrefix(tag, loadedTagStart) {
				loadedImageIDs[taggedName] = foundImage.ID
			}
		}
	}

	runNames := map[string]string{}
	for _, imageName := range imageNames {
		taggedNamePrefix, err := buildTaggedNamePrefix(imageName)
		if err != nil {
			return nil, err
		}
		if digestNames[normalizeImageName(imageName)] {
			runNames[imageName] = imageName
			continue
		}
		for taggedName, imageID := range loadedImageIDs {
			taggedID, ok := strings.CutPrefix(taggedName, taggedNamePrefix)
			// The tag ends with the ID of the image that it was given to.
			// Ignore a tag that somebody has moved to another image.
			if ok && imageID == "sha256:"+taggedID {
				runNames[imageName] = imageID
			}
		}
	}
	return runNames, nil
}

// hasPlatformContent reports whether Docker has the content of an image for a
// platform. The containerd store lists all the platforms of an image, and may have
// the content of another one only. hasPlatformContent also returns true for an
// image that does not exist for this platform, which Docker may still run, and in
// the older store, which lists no platform.
func hasPlatformContent(foundImage image.Summary, platformMatcher platforms.MatchComparer) bool {
	var platformManifest *image.ManifestSummary
	for _, manifest := range foundImage.Manifests {
		if manifest.ImageData == nil || !platformMatcher.Match(manifest.ImageData.Platform) {
			continue
		}
		if platformManifest == nil || platformMatcher.Less(manifest.ImageData.Platform, platformManifest.ImageData.Platform) {
			platformManifest = &manifest
		}
	}
	return platformManifest == nil || platformManifest.Available
}
