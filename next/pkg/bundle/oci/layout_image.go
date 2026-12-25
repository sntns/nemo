package oci

import (
	"bytes"
	"io"

	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/partial"
	"github.com/google/go-containerregistry/pkg/v1/types"

	"github.com/sntns/nemo/next/pkg/errdefs"
)

var (
	_ v1.ImageIndex               = (*layoutIndex)(nil)
	_ partial.CompressedImageCore = (*layoutImage)(nil)
	_ partial.CompressedLayer     = layoutLayer{}
)

// layoutIndex is an index of a layout.
type layoutIndex struct {
	folder      layoutFolder
	mediaType   types.MediaType
	rawManifest []byte
}

func (i *layoutIndex) MediaType() (types.MediaType, error) { return i.mediaType, nil }

func (i *layoutIndex) RawManifest() ([]byte, error) { return i.rawManifest, nil }

func (i *layoutIndex) Digest() (v1.Hash, error) { return partial.Digest(i) }

func (i *layoutIndex) Size() (int64, error) { return partial.Size(i) }

func (i *layoutIndex) IndexManifest() (*v1.IndexManifest, error) {
	return v1.ParseIndexManifest(bytes.NewReader(i.rawManifest))
}

func (i *layoutIndex) Image(digest v1.Hash) (v1.Image, error) {
	manifest, err := i.folder.readManifest(digest)
	if err != nil {
		return nil, err
	}
	image, isImage := manifest.(v1.Image)
	if !isImage {
		return nil, errdefs.Errorf(errdefs.ErrInvalid, "manifest %s does not have the type that the index gives", digest)
	}
	return image, nil
}

func (i *layoutIndex) ImageIndex(digest v1.Hash) (v1.ImageIndex, error) {
	manifest, err := i.folder.readManifest(digest)
	if err != nil {
		return nil, err
	}
	index, isIndex := manifest.(v1.ImageIndex)
	if !isIndex {
		return nil, errdefs.Errorf(errdefs.ErrInvalid, "manifest %s does not have the type that the index gives", digest)
	}
	return index, nil
}

// Layer returns an entry of the index that is neither an image nor an index.
// go-containerregistry looks for this method with a type assertion when it
// writes an index.
func (i *layoutIndex) Layer(digest v1.Hash) (v1.Layer, error) {
	indexManifest, err := i.IndexManifest()
	if err != nil {
		return nil, err
	}
	for _, descriptor := range indexManifest.Manifests {
		if descriptor.Digest == digest {
			return partial.CompressedToLayer(layoutLayer{folder: i.folder, descriptor: descriptor})
		}
	}
	return nil, errdefs.Errorf(errdefs.ErrNotFound, "layer %s is not in the index", digest)
}

// layoutImage is an image of a layout. partial.CompressedToImage turns it into
// a v1.Image.
type layoutImage struct {
	folder      layoutFolder
	mediaType   types.MediaType
	rawManifest []byte
}

func (i *layoutImage) MediaType() (types.MediaType, error) { return i.mediaType, nil }

func (i *layoutImage) RawManifest() ([]byte, error) { return i.rawManifest, nil }

func (i *layoutImage) Manifest() (*v1.Manifest, error) { return partial.Manifest(i) }

func (i *layoutImage) RawConfigFile() ([]byte, error) {
	manifest, err := i.Manifest()
	if err != nil {
		return nil, err
	}
	return i.folder.readBlob(manifest.Config.Digest)
}

func (i *layoutImage) LayerByDigest(digest v1.Hash) (partial.CompressedLayer, error) {
	descriptor, err := partial.BlobDescriptor(i, digest)
	if err != nil {
		return nil, err
	}
	return layoutLayer{folder: i.folder, descriptor: *descriptor}, nil
}

// layoutLayer is a layer of a layout.
type layoutLayer struct {
	folder     layoutFolder
	descriptor v1.Descriptor
}

func (l layoutLayer) Digest() (v1.Hash, error) { return l.descriptor.Digest, nil }

func (l layoutLayer) Size() (int64, error) { return l.descriptor.Size, nil }

func (l layoutLayer) MediaType() (types.MediaType, error) { return l.descriptor.MediaType, nil }

func (l layoutLayer) Compressed() (io.ReadCloser, error) {
	return l.folder.openBlob(l.descriptor.Digest)
}
