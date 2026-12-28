package manifest

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/distribution/reference"

	"github.com/sntns/nemo/next/pkg/errdefs"
)

// Address is the parsed address of a bundle or of an image, in a registry or on
// this disk.
type Address struct {
	// Reference is the full name in a registry, such as
	// docker.io/example/db:1.2.0. It is nil for an address on this disk.
	Reference reference.Named
	// Path is the absolute path of an OCI layout or of a bundle.json.
	Path string
	// Tag and Digest select the version. The digest wins.
	Tag    string
	Digest string
}

// ParseAddress parses an address. It is docker://REPOSITORY[:TAG][@DIGEST],
// where docker:// is optional, or oci:PATH[:TAG][@DIGEST], or the path of a
// bundle.json. This path must be absolute, because a relative one looks like a
// repository: see MakeAddressAbsolute.
func ParseAddress(text string) (Address, error) {
	layoutPath, ok := strings.CutPrefix(text, "oci:")
	if ok {
		if layoutPath == "" {
			return Address{}, errdefs.Errorf(errdefs.ErrInvalid, "%s: expected oci:PATH, with the path of an OCI layout", text)
		}
		// Look for the tag and the digest in the last part of the path only,
		// because a parent folder may have a colon in its name.
		parentFolder, folderName := filepath.Split(layoutPath)
		folderName, digest, _ := strings.Cut(folderName, "@")
		folderName, tag, _ := strings.Cut(folderName, ":")
		absolutePath, err := filepath.Abs(parentFolder + folderName)
		if err != nil {
			return Address{}, err
		}
		return Address{
			Path:   absolutePath,
			Tag:    tag,
			Digest: digest,
		}, nil
	}

	if IsAbsolutePath(text) {
		absolutePath, err := filepath.Abs(text)
		if err != nil {
			return Address{}, err
		}
		return Address{Path: absolutePath}, nil
	}

	namedReference, err := reference.ParseNormalizedNamed(strings.TrimPrefix(text, "docker://"))
	if err != nil {
		return Address{}, errdefs.Errorf(errdefs.ErrInvalid, "%s: %w", text, err)
	}
	address := Address{Reference: namedReference}
	taggedReference, ok := namedReference.(reference.Tagged)
	if ok {
		address.Tag = taggedReference.Tag()
	}
	digestedReference, ok := namedReference.(reference.Digested)
	if ok {
		address.Digest = digestedReference.Digest().String()
	}
	return address, nil
}

// Repository returns the address without its version, such as
// registry.example.com/shop/api or oci:/build/api.oci.
func (a Address) Repository() string {
	if a.Reference != nil {
		return a.Reference.Name()
	}
	return "oci:" + a.Path
}

// MakeAddressAbsolute makes the path of an address of the manifest absolute, so
// that the address is also valid from another folder. An address that starts
// with docker:// does not change. An address without docker:// or oci: is the
// path of a bundle.json, even if it looks like the name of a repository.
func MakeAddressAbsolute(address, baseDirectory string) string {
	layoutPath, ok := strings.CutPrefix(address, "oci:")
	if ok {
		return "oci:" + makePathAbsolute(layoutPath, baseDirectory)
	}
	if address == "" || strings.Contains(address, "://") {
		return address
	}
	return makePathAbsolute(address, baseDirectory)
}

// IsAbsolutePath reports whether a path that a person writes is the same from every folder.
// On Windows, /srv/shop is on the current drive.
func IsAbsolutePath(path string) bool {
	return filepath.IsAbs(path) || (path != "" && os.IsPathSeparator(path[0]))
}

func makePathAbsolute(path, baseDirectory string) string {
	if !IsAbsolutePath(path) {
		path = filepath.Join(baseDirectory, path)
	}
	absolutePath, err := filepath.Abs(path)
	if err != nil {
		return filepath.Clean(path)
	}
	return absolutePath
}
