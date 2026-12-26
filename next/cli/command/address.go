package command

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/sntns/nemo/next/pkg/manifest"
)

const (
	registryPrefix  = "docker://"
	ociLayoutPrefix = "oci:"
)

// BundleAddressForms says in the help of a command how to write the address of a bundle.
// ResolveBundleAddress reads these forms.
const BundleAddressForms = "docker://REPOSITORY[:TAG] in a registry (docker:// may be left out), oci:PATH[:TAG] in an OCI layout (a folder), or the path of a bundle.json"

// IsRegistryReference reports whether an address is that of an image or a bundle
// in a registry.
func IsRegistryReference(address string) bool {
	return strings.HasPrefix(address, registryPrefix)
}

// IsOCILayout reports whether an address is that of an OCI layout.
func IsOCILayout(address string) bool {
	return strings.HasPrefix(address, ociLayoutPrefix)
}

// ResolveBundleAddress returns the address of a bundle given on the command
// line. It works as helm does for a chart: a bundle written as a path is a file,
// and so is one that exists on the disk, or whose name ends with .json. Anything
// else is in a registry.
func ResolveBundleAddress(bundle string) string {
	if IsRegistryReference(bundle) || IsOCILayout(bundle) {
		return manifest.MakeAddressAbsolute(bundle, "")
	}
	if filepath.IsAbs(bundle) || strings.HasPrefix(bundle, ".") || strings.HasSuffix(bundle, ".json") {
		return manifest.MakeAddressAbsolute(bundle, "")
	}
	if _, err := os.Stat(bundle); err != nil {
		return registryPrefix + bundle
	}
	return manifest.MakeAddressAbsolute(bundle, "")
}
