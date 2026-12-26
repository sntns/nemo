package installation

import (
	"github.com/distribution/reference"
	"github.com/spf13/pflag"

	"github.com/sntns/nemo/next/cli/command"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/manifest"
)

// bundleOptions are the flags that select the bundle of an installation.
type bundleOptions struct {
	address string
	version string
}

func (o *bundleOptions) AddFlags(flags *pflag.FlagSet) {
	flags.StringVar(&o.address, "bundle", "", "the `ADDRESS` of the bundle: "+command.BundleAddressForms)
	flags.StringVar(&o.version, "version", "", "the `VERSION` of the bundle; it cannot be used with a --bundle that has a tag")
}

// ParseReference returns the bundle for the manifest. It is empty without
// --bundle.
func (o *bundleOptions) ParseReference() (manifest.BundleRef, error) {
	if o.address == "" {
		return manifest.BundleRef{}, nil
	}
	address := command.ResolveBundleAddress(o.address)
	if !command.IsRegistryReference(address) {
		return manifest.BundleRef{File: address, Version: o.version}, nil
	}
	parsedAddress, err := manifest.ParseAddress(address)
	if err != nil {
		return manifest.BundleRef{}, err
	}
	bundle := manifest.BundleRef{
		Repository: parsedAddress.Reference.Name(),
		Version:    o.version,
	}
	if taggedReference, ok := parsedAddress.Reference.(reference.Tagged); ok {
		if o.version != "" {
			return manifest.BundleRef{}, errdefs.Errorf(errdefs.ErrInvalid, "--version cannot be used with --bundle %s, which already has a version", o.address)
		}
		bundle.Version = taggedReference.Tag()
	}
	if digestedReference, ok := parsedAddress.Reference.(reference.Digested); ok {
		bundle.Digest = digestedReference.Digest().String()
	}
	return bundle, nil
}
