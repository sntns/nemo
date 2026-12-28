package cnab

import (
	"errors"
	"fmt"

	"github.com/distribution/reference"
	"github.com/opencontainers/go-digest"
)

// OCIReference is the name of an image or of a bundle in a registry.
type OCIReference struct {
	Named reference.Named
}

// ParseOCIReference parses a name as docker does: nginx is
// docker.io/library/nginx.
func ParseOCIReference(value string) (OCIReference, error) {
	named, err := reference.ParseNormalizedNamed(value)
	if err != nil {
		return OCIReference{}, fmt.Errorf("failed to parse named reference %s: %w", value, err)
	}
	return OCIReference{Named: named}, nil
}

// String returns the name as docker shows it, without docker.io/library.
func (ociReference OCIReference) String() string {
	if ociReference.Named == nil {
		return ""
	}
	return reference.FamiliarString(ociReference.Named)
}

// Registry returns the registry, ghcr.io for ghcr.io/sntns/web:1.4.0.
func (ociReference OCIReference) Registry() string {
	if ociReference.Named == nil {
		return ""
	}
	return reference.Domain(ociReference.Named)
}

// HasDigest reports whether the reference has a digest, with or without a tag.
func (ociReference OCIReference) HasDigest() bool {
	_, ok := ociReference.Named.(reference.Digested)
	return ok
}

// WithDigest returns the reference with this digest. It keeps the tag.
func (ociReference OCIReference) WithDigest(imageDigest digest.Digest) (OCIReference, error) {
	if ociReference.Named == nil {
		return OCIReference{}, errors.New("OCIReference has not been initialized")
	}
	digestedReference, err := reference.WithDigest(ociReference.Named, imageDigest)
	if err != nil {
		return OCIReference{}, err
	}
	return OCIReference{Named: digestedReference}, nil
}
