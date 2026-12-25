package oci

import (
	"context"

	"github.com/sntns/nemo/next/pkg/errdefs"
)

// Copy copies a bundle with its images, and returns its new address.
func (s *Source) Copy(ctx context.Context, sourceAddress, destinationAddress string) (string, error) {
	parsedSourceAddress, err := parseBundleAddress(sourceAddress)
	if err != nil {
		return "", err
	}
	if parsedSourceAddress.isFile() {
		return "", errdefs.Errorf(errdefs.ErrInvalid, "%s is a bundle.json without its images: give the bundle as docker://REFERENCE or oci:PATH", sourceAddress)
	}
	foundBundle, err := s.loadBundle(ctx, parsedSourceAddress)
	if err != nil {
		return "", describeError(err, parsedSourceAddress)
	}
	return s.writeBundle(ctx, foundBundle.index, foundBundle.document.Version, destinationAddress, []bundleAddress{parsedSourceAddress})
}
