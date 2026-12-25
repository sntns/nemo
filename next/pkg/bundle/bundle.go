// Package bundle defines how nemo reads and writes bundles. They are in a
// registry, in an OCI layout, or in a bundle.json.
package bundle

import (
	"context"

	"github.com/google/go-containerregistry/pkg/authn"

	"github.com/sntns/nemo/next/pkg/target"
)

// PulledBundle is a bundle that was read from its address.
type PulledBundle struct {
	Address string
	Digest  string
	// JSON is the bundle.json, byte for byte.
	JSON []byte
	// Images has the address of each image. The key is the name of the image in
	// the bundle.json. The address is name@digest, which a target can pull. It
	// may be in another registry than the key, if the bundle was copied. For a
	// bundle of an OCI layout, the address is oci:PATH@digest, which a target
	// cannot pull.
	Images map[string]string
}

// Source reads bundles.
type Source interface {
	// Pull reads the bundle at an address. If digest is not empty, Pull reads
	// the bundle that has this digest, even if the tag of the address has
	// moved.
	Pull(ctx context.Context, address, digest string) (PulledBundle, error)
}

// TagLister is implemented by a Source that lists the tags of a repository.
type TagLister interface {
	// ListTags returns the tags of a repository.
	ListTags(ctx context.Context, repository string) ([]string, error)
}

// ImageSource is implemented by a Source that also reads the images. nemo uses
// it to load the images into a target that does not pull them from a registry.
type ImageSource interface {
	// OpenImage opens an image for one platform. The address is written as in
	// PulledBundle. If the image has only one platform, OpenImage returns it
	// even if it is another platform. The blobs are read when the caller opens
	// them, so ctx must not end before.
	OpenImage(ctx context.Context, address, platform string) (target.Image, error)
}

// Writer is implemented by a Source that also writes bundles, in a registry or
// in an OCI layout. nemo uses it to build and to copy bundles. A written bundle
// always has a tag. It is the tag of the address, or the version of the bundle
// if the address has no tag.
type Writer interface {
	// ResolveImage finds an image to put in a bundle. If the image has several
	// platforms, the descriptor is that of its index, which has all of them.
	ResolveImage(ctx context.Context, address string) (ImageDescriptor, error)
	// Push writes a bundle.json with its images, and returns its address with
	// the tag and the digest. images has the address to read each image from,
	// as in PulledBundle. Push returns an error if an image is not the one that
	// the bundle.json declares.
	Push(ctx context.Context, bundleJSON []byte, images map[string]string, address string) (string, error)
	// Copy copies a bundle with its images, and returns its new address. The
	// copy is identical, so it has the same digest.
	Copy(ctx context.Context, sourceAddress, destinationAddress string) (string, error)
}

// ImageDescriptor has what a bundle.json declares about an image, and the
// address of the image, as in PulledBundle.
type ImageDescriptor struct {
	Address   string
	Digest    string
	Size      int64
	MediaType string
}

// Factory opens a Source with the logins to the registries. It does not connect
// to them.
type Factory func(keychain authn.Keychain) Source

// NewStaticFactory returns a Factory that always returns the same Source.
func NewStaticFactory(source Source) Factory {
	return func(authn.Keychain) Source { return source }
}
