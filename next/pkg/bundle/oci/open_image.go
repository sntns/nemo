package oci

import (
	"bytes"
	"context"
	"io"
	"strings"

	"github.com/containerd/platforms"
	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/mutate"
	"github.com/google/go-containerregistry/pkg/v1/partial"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/target"
)

// OpenImage returns the manifests, the config and the layers of an image, for one
// platform.
func (s *Source) OpenImage(ctx context.Context, address, platform string) (target.Image, error) {
	parsedAddress, err := parseBundleAddress(address)
	if err != nil {
		return target.Image{}, err
	}
	foundManifest, err := s.findManifest(ctx, parsedAddress)
	if err != nil {
		return target.Image{}, describeError(err, parsedAddress)
	}

	// manifests goes from the manifest at the address down to that of the image.
	manifests := []mutate.Appendable{foundManifest}
	image, isImage := foundManifest.(v1.Image)
	index, isIndex := foundManifest.(v1.ImageIndex)
	if !isImage && !isIndex {
		return target.Image{}, describeError(errdefs.Errorf(errdefs.ErrInvalid, "not an image"), parsedAddress)
	}
	if isIndex {
		selectedImage, err := selectPlatformImage(index, platform)
		if err != nil {
			return target.Image{}, describeError(err, parsedAddress)
		}
		for _, nestedIndex := range selectedImage.nestedIndexes {
			manifests = append(manifests, nestedIndex)
		}
		image, err = selectedImage.parentIndex.Image(selectedImage.digest)
		if err != nil {
			return target.Image{}, describeError(err, parsedAddress)
		}
		manifests = append(manifests, image)
	}

	openedImage := target.Image{Name: address}
	for _, manifest := range manifests {
		descriptor, err := partial.Descriptor(manifest)
		if err != nil {
			return target.Image{}, describeError(err, parsedAddress)
		}
		rawManifest, err := manifest.(partial.WithRawManifest).RawManifest() // an index and an image both have one
		if err != nil {
			return target.Image{}, describeError(err, parsedAddress)
		}
		openedImage.Manifests = append(openedImage.Manifests, newBlob(*descriptor, rawManifest))
	}

	imageManifest, err := image.Manifest()
	if err != nil {
		return target.Image{}, describeError(err, parsedAddress)
	}
	rawConfig, err := image.RawConfigFile()
	if err != nil {
		return target.Image{}, describeError(err, parsedAddress)
	}
	openedImage.Config = newBlob(imageManifest.Config, rawConfig)

	layers, err := image.Layers()
	if err != nil {
		return target.Image{}, describeError(err, parsedAddress)
	}
	for i, layer := range layers {
		descriptor := imageManifest.Layers[i]
		openedImage.Layers = append(openedImage.Layers, target.Blob{
			MediaType: string(descriptor.MediaType),
			Digest:    descriptor.Digest.String(),
			Size:      descriptor.Size,
			Open:      layer.Compressed,
		})
	}
	return openedImage, nil
}

// newBlob returns a blob whose data is in memory and was already checked
// against its digest.
func newBlob(descriptor v1.Descriptor, data []byte) target.Blob {
	return target.Blob{
		MediaType: string(descriptor.MediaType),
		Digest:    descriptor.Digest.String(),
		Size:      descriptor.Size,
		Open: func() (io.ReadCloser, error) {
			return io.NopCloser(bytes.NewReader(data)), nil
		},
	}
}

// platformImage is an image of an index, for one platform.
type platformImage struct {
	platform ocispec.Platform
	digest   v1.Hash
	// parentIndex is the index that lists the image. nestedIndexes are the
	// indexes between the first index and the image, without the first index.
	// It is empty if the first index lists the image.
	parentIndex   v1.ImageIndex
	nestedIndexes []v1.ImageIndex
}

// selectPlatformImage returns the image of an index for a platform. It chooses
// the image as containerd does.
func selectPlatformImage(index v1.ImageIndex, platform string) (*platformImage, error) {
	expectedPlatform, err := platforms.Parse(platform)
	if err != nil {
		return nil, errdefs.Errorf(errdefs.ErrInvalid, "platform %s: %w", platform, err)
	}
	platformImages, err := listPlatformImages(index)
	if err != nil {
		return nil, err
	}
	if len(platformImages) == 0 {
		return nil, errdefs.Errorf(errdefs.ErrNotFound, "the index does not contain any image")
	}

	matcher := platforms.Only(expectedPlatform)
	var selectedImage *platformImage
	var availablePlatforms []string
	for _, candidate := range platformImages {
		availablePlatforms = append(availablePlatforms, platforms.Format(candidate.platform))
		if !matcher.Match(candidate.platform) {
			continue
		}
		if selectedImage == nil || matcher.Less(candidate.platform, selectedImage.platform) {
			selectedImage = &candidate
		}
	}
	if selectedImage == nil {
		return nil, errdefs.Errorf(errdefs.ErrNotFound, "the image is available for %s, but not for %s", strings.Join(availablePlatforms, ", "), platform)
	}
	return selectedImage, nil
}

// listPlatformImages returns the images of an index and of its nested indexes.
func listPlatformImages(index v1.ImageIndex) ([]platformImage, error) {
	indexManifest, err := index.IndexManifest()
	if err != nil {
		return nil, err
	}
	var platformImages []platformImage
	for _, descriptor := range indexManifest.Manifests {
		if descriptor.MediaType.IsIndex() {
			nestedIndex, err := index.ImageIndex(descriptor.Digest)
			if err != nil {
				return nil, err
			}
			nestedImages, err := listPlatformImages(nestedIndex)
			if err != nil {
				return nil, err
			}
			for _, nestedImage := range nestedImages {
				nestedImage.nestedIndexes = append([]v1.ImageIndex{nestedIndex}, nestedImage.nestedIndexes...)
				platformImages = append(platformImages, nestedImage)
			}
			continue
		}
		if !descriptor.MediaType.IsImage() {
			continue
		}

		platform := descriptor.Platform
		if platform == nil {
			// If the index does not have the platform, the config of the image
			// has it.
			image, err := index.Image(descriptor.Digest)
			if err != nil {
				return nil, err
			}
			config, err := image.ConfigFile()
			if err != nil {
				return nil, err
			}
			platform = config.Platform()
		}
		// An attestation of buildx has the platform unknown. It is not an image.
		if platform == nil || platform.OS == "" || platform.OS == "unknown" {
			continue
		}
		platformImages = append(platformImages, platformImage{
			platform: platforms.Normalize(ocispec.Platform{
				OS:           platform.OS,
				Architecture: platform.Architecture,
				Variant:      platform.Variant,
				OSVersion:    platform.OSVersion,
				OSFeatures:   platform.OSFeatures,
			}),
			digest:      descriptor.Digest,
			parentIndex: index,
		})
	}
	return platformImages, nil
}
