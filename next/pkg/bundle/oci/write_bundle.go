package oci

import (
	"cmp"
	"context"

	"github.com/distribution/reference"
	"github.com/google/go-containerregistry/pkg/name"
	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/remote"

	"github.com/sntns/nemo/next/pkg/errdefs"
)

// writeBundle writes the index of a bundle with everything that it refers to,
// and returns its new address. The images are read from parsedSourceAddresses
// while the index is written. These addresses are only used for the errors.
func (s *Source) writeBundle(ctx context.Context, index v1.ImageIndex, version, destinationAddress string, parsedSourceAddresses []bundleAddress) (string, error) {
	parsedDestination, err := parseBundleAddress(destinationAddress)
	if err != nil {
		return "", err
	}
	if parsedDestination.isFile() || parsedDestination.Digest != "" {
		return "", errdefs.Errorf(errdefs.ErrInvalid, "invalid destination %s: expected docker://REPOSITORY[:TAG] or oci:PATH[:TAG]", destinationAddress)
	}
	digest, err := index.Digest()
	if err != nil {
		return "", err
	}
	tag := cmp.Or(parsedDestination.Tag, version)
	// A tag of a layout must also be valid in a registry.
	if _, err := reference.WithTag(placeholderRepository, tag); err != nil {
		return "", errdefs.Errorf(errdefs.ErrInvalid, "%s: %q is not a valid tag: %w", destinationAddress, tag, err)
	}

	writtenAddress := parsedDestination.Repository() + ":" + tag + "@" + digest.String()
	allAddresses := append([]bundleAddress{parsedDestination}, parsedSourceAddresses...)
	if parsedDestination.isInLayout() {
		if err := newLayoutFolder(ctx, parsedDestination.Path).writeIndex(index, tag); err != nil {
			return "", describeError(err, findFailedAddress(err, allAddresses))
		}
		return writtenAddress, nil
	}

	tagName, err := name.NewTag(parsedDestination.Reference.Name() + ":" + tag)
	if err != nil {
		return "", describeError(err, parsedDestination)
	}
	if err := remote.WriteIndex(tagName, index, s.remoteOptions(ctx)...); err != nil {
		return "", describeError(err, findFailedAddress(err, allAddresses))
	}
	return "docker://" + writtenAddress, nil
}
