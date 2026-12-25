package oci

import (
	"context"

	cnab "github.com/cnabio/cnab-go/bundle"
	"github.com/cnabio/cnab-to-oci/converter"
	"github.com/cnabio/cnab-to-oci/relocation"
	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/empty"
	"github.com/google/go-containerregistry/pkg/v1/mutate"
	"github.com/google/go-containerregistry/pkg/v1/partial"
	"github.com/google/go-containerregistry/pkg/v1/types"

	"github.com/sntns/nemo/next/pkg/errdefs"
)

// Push writes a bundle.json with its images, and returns its address.
func (s *Source) Push(ctx context.Context, bundleJSON []byte, images map[string]string, address string) (string, error) {
	document, err := cnab.Unmarshal(bundleJSON)
	if err != nil {
		return "", errdefs.Errorf(errdefs.ErrInvalid, "%w", err)
	}

	// This only finds the images. writeBundle reads them while it writes the
	// index.
	manifestsByDigest := map[string]mutate.Appendable{}
	imageRelocations := relocation.ImageRelocationMap{}
	var parsedImageAddresses []bundleAddress
	for _, image := range listImages(document) {
		parsedImageAddress, err := parseBundleAddress(images[image.Image])
		if err != nil {
			return "", errdefs.Errorf(errdefs.ErrInvalid, "the address of image %s: %w", image.Image, err)
		}
		imageManifest, err := s.findManifest(ctx, parsedImageAddress)
		if err != nil {
			return "", describeError(err, parsedImageAddress)
		}
		imageDigest, err := imageManifest.Digest()
		if err != nil {
			return "", describeError(err, parsedImageAddress)
		}
		if imageDigest.String() != image.Digest {
			return "", errdefs.Errorf(errdefs.ErrConflict, "%s now has the digest %s, but the bundle was built with %s: build the bundle again", parsedImageAddress.givenAddress, imageDigest, image.Digest)
		}
		manifestsByDigest[imageDigest.String()] = imageManifest
		imageRelocations[image.Image] = placeholderRepository.Name() + "@" + imageDigest.String()
		parsedImageAddresses = append(parsedImageAddresses, parsedImageAddress)
	}

	preparedConfig, err := converter.PrepareForPush(document)
	if err != nil {
		return "", err
	}
	configImage, err := partial.CompressedToImage(bundleConfigImage{preparedConfig})
	if err != nil {
		return "", err
	}
	manifestsByDigest[preparedConfig.ManifestDescriptor.Digest.String()] = configImage

	indexManifest, err := converter.ConvertBundleToOCIIndex(document, placeholderRepository, preparedConfig.ManifestDescriptor, imageRelocations)
	if err != nil {
		return "", errdefs.Errorf(errdefs.ErrInvalid, "%w", err)
	}
	var addenda []mutate.IndexAddendum
	for _, descriptor := range indexManifest.Manifests {
		addenda = append(addenda, mutate.IndexAddendum{
			Add:        manifestsByDigest[descriptor.Digest.String()],
			Descriptor: v1.Descriptor{Annotations: descriptor.Annotations},
		})
	}
	index := mutate.AppendManifests(empty.Index, addenda...)
	annotatedIndex := mutate.Annotations(index, indexManifest.Annotations).(v1.ImageIndex)
	return s.writeBundle(ctx, annotatedIndex, document.Version, address, parsedImageAddresses)
}

// bundleConfigImage is the image that carries the bundle.json as its config.
type bundleConfigImage struct {
	*converter.PreparedBundleConfig
}

func (i bundleConfigImage) MediaType() (types.MediaType, error) {
	return types.MediaType(i.ManifestDescriptor.MediaType), nil
}

func (i bundleConfigImage) RawManifest() ([]byte, error) { return i.Manifest, nil }

func (i bundleConfigImage) RawConfigFile() ([]byte, error) { return i.ConfigBlob, nil }

func (i bundleConfigImage) LayerByDigest(digest v1.Hash) (partial.CompressedLayer, error) {
	return nil, errdefs.Errorf(errdefs.ErrNotFound, "%s: a bundle.json has no layer", digest)
}
