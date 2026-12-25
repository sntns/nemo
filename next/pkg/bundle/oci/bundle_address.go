package oci

import (
	"strings"

	"github.com/distribution/reference"
	"github.com/google/go-containerregistry/pkg/name"

	"github.com/sntns/nemo/next/pkg/manifest"
)

// bundleAddress is the parsed address of a bundle or of an image.
type bundleAddress struct {
	manifest.Address
	// givenAddress is the address as the user wrote it, for the errors.
	givenAddress string
}

func parseBundleAddress(givenAddress string) (bundleAddress, error) {
	parsedAddress, err := manifest.ParseAddress(givenAddress)
	if err != nil {
		return bundleAddress{}, err
	}
	return bundleAddress{
		Address:      parsedAddress,
		givenAddress: givenAddress,
	}, nil
}

func (a bundleAddress) isInRegistry() bool {
	return a.Reference != nil
}

func (a bundleAddress) isInLayout() bool {
	return strings.HasPrefix(a.givenAddress, "oci:")
}

// isFile reports whether the address is the path of a bundle.json. It does not
// tell whether the file exists.
func (a bundleAddress) isFile() bool {
	return !a.isInRegistry() && !a.isInLayout()
}

// isServedBy reports whether a host is that of the registry of the address. The
// host of docker.io is index.docker.io.
func (a bundleAddress) isServedBy(host string) bool {
	if !a.isInRegistry() {
		return false
	}
	registryName, err := name.NewRegistry(reference.Domain(a.Reference))
	return err == nil && registryName.RegistryStr() == host
}
