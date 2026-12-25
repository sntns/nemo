// Package oci reads and writes bundles in registries and in OCI layouts. It
// also reads a bundle.json. The format of a bundle is that of cnab-to-oci,
// which Porter uses too. A bundle is an OCI index. Its first manifest is an
// image without a layer, whose config is the bundle.json. The other manifests
// are the images of the bundle.
package oci

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"

	cnab "github.com/cnabio/cnab-go/bundle"
	"github.com/cnabio/cnab-to-oci/converter"
	"github.com/distribution/reference"
	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/google/go-containerregistry/pkg/name"
	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/mutate"
	"github.com/google/go-containerregistry/pkg/v1/remote"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"

	"github.com/sntns/nemo/next/pkg/bundle"
	"github.com/sntns/nemo/next/pkg/errdefs"
)

var (
	_ bundle.Source      = (*Source)(nil)
	_ bundle.TagLister   = (*Source)(nil)
	_ bundle.Writer      = (*Source)(nil)
	_ bundle.ImageSource = (*Source)(nil)
)

// Source reads and writes bundles with the logins of a keychain.
type Source struct{ keychain authn.Keychain }

// Open is a bundle.Factory.
func Open(keychain authn.Keychain) bundle.Source {
	return &Source{keychain: keychain}
}

var errNoBundle = errdefs.Errorf(errdefs.ErrInvalid, "this is an image, not a bundle")

// placeholderRepository is given to cnab-to-oci when an image is not in a
// repository, because cnab-to-oci always needs one.
var placeholderRepository, _ = reference.ParseNormalizedNamed("nowhere/bundle") //nolint:errcheck // this name is valid

// loadedBundle is a bundle that was read in a registry or in a layout.
type loadedBundle struct {
	index      v1.ImageIndex
	digest     string
	bundleJSON []byte
	document   *cnab.Bundle
	// imageAddresses has the address of each image, by its name in the
	// bundle.json.
	imageAddresses map[string]string
}

// loadBundle finds the index of a bundle, and reads its bundle.json.
func (s *Source) loadBundle(ctx context.Context, parsedAddress bundleAddress) (*loadedBundle, error) {
	foundManifest, err := s.findManifest(ctx, parsedAddress)
	if err != nil {
		return nil, err
	}
	digest, err := foundManifest.Digest()
	if err != nil {
		return nil, err
	}
	index, isIndex := foundManifest.(v1.ImageIndex)
	if !isIndex {
		return nil, errNoBundle
	}

	rawIndex, err := index.RawManifest()
	if err != nil {
		return nil, err
	}
	var indexManifest ocispec.Index
	if err := json.Unmarshal(rawIndex, &indexManifest); err != nil {
		return nil, errdefs.Errorf(errdefs.ErrInvalid, "%w", err)
	}
	configDescriptor, err := converter.GetBundleConfigManifestDescriptor(&indexManifest)
	if err != nil {
		return nil, errNoBundle
	}
	configDigest, err := v1.NewHash(string(configDescriptor.Digest))
	if err != nil {
		return nil, errdefs.Errorf(errdefs.ErrInvalid, "%w", err)
	}
	configImage, err := index.Image(configDigest)
	if err != nil {
		return nil, err
	}
	bundleJSON, err := configImage.RawConfigFile()
	if err != nil {
		return nil, err
	}
	document, err := cnab.Unmarshal(bundleJSON)
	if err != nil {
		return nil, errdefs.Errorf(errdefs.ErrInvalid, "%w", err)
	}

	// Start with the addresses of the bundle.json, then replace those of the images
	// that the index has. These are in the same place as the index.
	repository := parsedAddress.Reference
	if !parsedAddress.isInRegistry() {
		repository = placeholderRepository
	}
	addressesInIndex, err := converter.GenerateRelocationMap(&indexManifest, document, repository)
	if err != nil {
		return nil, errdefs.Errorf(errdefs.ErrInvalid, "%w", err)
	}
	imageAddresses := listDeclaredImageAddresses(document)
	for _, image := range listImages(document) {
		addressInIndex, ok := addressesInIndex[image.Image]
		if !ok {
			continue
		}
		_, digestInIndex, _ := strings.Cut(addressInIndex, "@")
		if image.Digest != "" && image.Digest != digestInIndex {
			return nil, errdefs.Errorf(errdefs.ErrIntegrity, "image %s has the digest %s in the index, but %s in the bundle.json", image.Image, digestInIndex, image.Digest)
		}
		if parsedAddress.isInRegistry() {
			imageAddresses[image.Image] = addressInIndex
		} else {
			imageAddresses[image.Image] = parsedAddress.Repository() + "@" + digestInIndex
		}
	}

	return &loadedBundle{
		index:          index,
		digest:         digest.String(),
		bundleJSON:     bundleJSON,
		document:       document,
		imageAddresses: imageAddresses,
	}, nil
}

// listImages returns the images of a bundle. The invocation image comes first.
func listImages(document *cnab.Bundle) []cnab.BaseImage {
	var images []cnab.BaseImage
	for _, invocationImage := range document.InvocationImages {
		images = append(images, invocationImage.BaseImage)
	}
	for _, imageKey := range slices.Sorted(maps.Keys(document.Images)) {
		images = append(images, document.Images[imageKey].BaseImage)
	}
	return images
}

// listDeclaredImageAddresses returns the address that the bundle.json declares
// for each image: its name and its digest. An image without a digest is not in
// the result.
func listDeclaredImageAddresses(document *cnab.Bundle) map[string]string {
	imageAddresses := map[string]string{}
	for _, image := range listImages(document) {
		imageReference, err := reference.ParseNormalizedNamed(image.Image)
		if err != nil || image.Digest == "" {
			continue
		}
		imageAddresses[image.Image] = reference.FamiliarName(imageReference) + "@" + image.Digest
	}
	return imageAddresses
}

// findManifest returns what is at an address. It is a v1.ImageIndex for a
// bundle or for an image of several platforms, and a v1.Image for the others.
func (s *Source) findManifest(ctx context.Context, parsedAddress bundleAddress) (mutate.Appendable, error) {
	if !parsedAddress.isInRegistry() {
		return newLayoutFolder(ctx, parsedAddress.Path).findManifest(parsedAddress.Tag, parsedAddress.Digest)
	}

	referenceText := parsedAddress.Reference.Name()
	if parsedAddress.Digest != "" {
		referenceText += "@" + parsedAddress.Digest
	} else if parsedAddress.Tag != "" {
		referenceText += ":" + parsedAddress.Tag
	}
	manifestReference, err := name.ParseReference(referenceText)
	if err != nil {
		return nil, errdefs.Errorf(errdefs.ErrInvalid, "%w", err)
	}
	descriptor, err := remote.Get(manifestReference, s.remoteOptions(ctx)...)
	if err != nil {
		return nil, err
	}
	if descriptor.MediaType.IsIndex() {
		return descriptor.ImageIndex()
	}
	return descriptor.Image()
}

func (s *Source) remoteOptions(ctx context.Context) []remote.Option {
	return []remote.Option{
		remote.WithContext(ctx),
		remote.WithAuthFromKeychain(s.keychain),
		remote.WithUserAgent("nemo"),
	}
}
