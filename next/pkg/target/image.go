package target

import (
	"io"
	"slices"
)

// How the images of a stack reach its target.
const (
	// ImagesRegistry is the default: the target pulls them from their registry.
	ImagesRegistry = "registry"
	// ImagesLoad is for a target of one machine: nemo loads them on it, and the
	// target needs no registry.
	ImagesLoad = "load"
)

// Image is an image for one platform. It has everything that a target needs to
// load it without a registry.
type Image struct {
	// Name is the name of the image in the bundle, written name@digest.
	Name string
	// Manifests starts with the manifest that has the digest of Name. If that
	// one is an index, the last one is the manifest of the platform.
	Manifests []Blob
	Config    Blob
	Layers    []Blob
}

// Blob is a part of an image: a manifest, a config or a layer.
type Blob struct {
	MediaType string
	Digest    string
	Size      int64
	// Open opens the content. The reader returns an error at the end if the
	// content does not have this digest.
	Open func() (io.ReadCloser, error)
}

// Blobs returns all the parts of an image, without duplicates.
func (image Image) Blobs() []Blob {
	allBlobs := slices.Concat(image.Manifests, []Blob{image.Config}, image.Layers)
	var blobs []Blob
	isListed := map[string]bool{}
	for _, blob := range allBlobs {
		if isListed[blob.Digest] {
			continue
		}
		isListed[blob.Digest] = true
		blobs = append(blobs, blob)
	}
	return blobs
}

// Machine is the machine that images are loaded on.
type Machine struct {
	// Platform is the platform of the images that it runs, such as linux/arm64.
	Platform string
	// OtherMachineCount is the number of other machines of the target. A loaded
	// image is not on them.
	OtherMachineCount int
}
