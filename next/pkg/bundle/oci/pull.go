package oci

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"

	cnab "github.com/cnabio/cnab-go/bundle"

	"github.com/sntns/nemo/next/pkg/bundle"
	"github.com/sntns/nemo/next/pkg/errdefs"
)

// Pull reads a bundle in a registry or in a layout, or a bundle.json.
func (s *Source) Pull(ctx context.Context, address, digest string) (bundle.PulledBundle, error) {
	parsedAddress, err := parseBundleAddress(address)
	if err != nil {
		return bundle.PulledBundle{}, err
	}
	if digest != "" {
		parsedAddress.Digest = digest
	}

	if !parsedAddress.isFile() {
		foundBundle, err := s.loadBundle(ctx, parsedAddress)
		if err != nil {
			return bundle.PulledBundle{}, describeError(err, parsedAddress)
		}
		return bundle.PulledBundle{
			Address: address,
			Digest:  foundBundle.digest,
			JSON:    foundBundle.bundleJSON,
			Images:  foundBundle.imageAddresses,
		}, nil
	}

	info, err := os.Stat(parsedAddress.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return bundle.PulledBundle{}, errdefs.Errorf(errdefs.ErrNotFound, "%s: this file does not exist", address)
	}
	if err != nil {
		return bundle.PulledBundle{}, describeError(err, parsedAddress)
	}
	if info.IsDir() {
		return bundle.PulledBundle{}, errdefs.Errorf(errdefs.ErrInvalid, "%s: this is a folder, not a bundle.json: for an OCI layout, write oci:%s", address, address)
	}
	if !info.Mode().IsRegular() {
		return bundle.PulledBundle{}, errdefs.Errorf(errdefs.ErrInvalid, "%s: this is not a regular file", address)
	}
	bundleJSON, err := os.ReadFile(parsedAddress.Path)
	if err != nil {
		return bundle.PulledBundle{}, describeError(err, parsedAddress)
	}
	fileHash := sha256.Sum256(bundleJSON)
	fileDigest := "sha256:" + hex.EncodeToString(fileHash[:])
	if parsedAddress.Digest != "" && parsedAddress.Digest != fileDigest {
		return bundle.PulledBundle{}, describeError(errdefs.Errorf(errdefs.ErrNotFound, "the digest of the file is no longer %s, but %s", parsedAddress.Digest, fileDigest), parsedAddress)
	}
	document, err := cnab.Unmarshal(bundleJSON)
	if err != nil {
		return bundle.PulledBundle{}, describeError(errdefs.Errorf(errdefs.ErrInvalid, "%w", err), parsedAddress)
	}
	return bundle.PulledBundle{
		Address: address,
		Digest:  fileDigest,
		JSON:    bundleJSON,
		Images:  listDeclaredImageAddresses(document),
	}, nil
}
