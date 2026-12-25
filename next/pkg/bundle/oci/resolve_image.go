package oci

import (
	"context"

	"github.com/google/go-containerregistry/pkg/v1/partial"

	"github.com/sntns/nemo/next/pkg/bundle"
)

// ResolveImage finds an image, or the index of an image of several platforms.
func (s *Source) ResolveImage(ctx context.Context, address string) (bundle.ImageDescriptor, error) {
	parsedAddress, err := parseBundleAddress(address)
	if err != nil {
		return bundle.ImageDescriptor{}, err
	}
	foundManifest, err := s.findManifest(ctx, parsedAddress)
	if err != nil {
		return bundle.ImageDescriptor{}, describeError(err, parsedAddress)
	}
	descriptor, err := partial.Descriptor(foundManifest)
	if err != nil {
		return bundle.ImageDescriptor{}, describeError(err, parsedAddress)
	}
	return bundle.ImageDescriptor{
		Address:   parsedAddress.Repository() + "@" + descriptor.Digest.String(),
		Digest:    descriptor.Digest.String(),
		Size:      descriptor.Size,
		MediaType: string(descriptor.MediaType),
	}, nil
}
