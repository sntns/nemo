package orchestratortest

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/rand"
	"testing"

	"github.com/google/go-containerregistry/pkg/authn"
	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/empty"
	"github.com/google/go-containerregistry/pkg/v1/layout"
	"github.com/google/go-containerregistry/pkg/v1/mutate"
	"github.com/google/go-containerregistry/pkg/v1/static"
	"github.com/google/go-containerregistry/pkg/v1/types"

	"github.com/sntns/nemo/next/pkg/bundle"
	"github.com/sntns/nemo/next/pkg/bundle/oci"
	"github.com/sntns/nemo/next/pkg/target"
)

// otherPlatform is a platform that no tested target runs.
const otherPlatform = "linux/s390x"

// NewImage returns an image of a repository. It has two platforms: the given
// one, and one that the target does not run. Every image has a different
// config, and all of them have the same layer.
func NewImage(t *testing.T, repository, platform string) target.Image {
	t.Helper()
	return openImage(t, repository, platform, newImageIndex(t, platform, true))
}

// newImageIndex returns an index of two platforms. If isPlatformListed is
// false, only the config of each image has its platform, and the index does
// not.
func newImageIndex(t *testing.T, platformName string, isPlatformListed bool) v1.ImageIndex {
	t.Helper()
	sharedContent := make([]byte, 1<<20)
	layerContent := bytes.Buffer{}
	archive := tar.NewWriter(&layerContent)
	if err := archive.WriteHeader(&tar.Header{Name: "shared", Mode: 0o644, Size: int64(len(sharedContent))}); err != nil {
		t.Fatal(err)
	}
	if _, err := archive.Write(sharedContent); err != nil {
		t.Fatal(err)
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	sharedLayer := static.NewLayer(layerContent.Bytes(), types.OCIUncompressedLayer)
	sharedLayerDigest, err := sharedLayer.Digest()
	if err != nil {
		t.Fatal(err)
	}

	index := mutate.IndexMediaType(empty.Index, types.OCIImageIndex)
	for _, name := range []string{otherPlatform, platformName} {
		platform, err := v1.ParsePlatform(name)
		if err != nil {
			t.Fatal(err)
		}
		emptyImage := mutate.ConfigMediaType(mutate.MediaType(empty.Image, types.OCIManifestSchema1), types.OCIConfigJSON)
		image, err := mutate.Append(emptyImage, mutate.Addendum{Layer: sharedLayer})
		if err != nil {
			t.Fatal(err)
		}
		image, err = mutate.ConfigFile(image, &v1.ConfigFile{
			OS:           platform.OS,
			Architecture: platform.Architecture,
			Variant:      platform.Variant,
			RootFS: v1.RootFS{
				Type:    "layers",
				DiffIDs: []v1.Hash{sharedLayerDigest},
			},
			Config: v1.Config{
				Entrypoint: []string{"/none"},
				Labels:     map[string]string{"build": rand.Text()},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		addendum := mutate.IndexAddendum{Add: image}
		if isPlatformListed {
			addendum.Platform = platform
		}
		index = mutate.AppendManifests(index, addendum)
	}
	return index
}

// openImage opens an index as nemo opens the images of a bundle.
func openImage(t *testing.T, repository, platform string, index v1.ImageIndex) target.Image {
	t.Helper()
	folder := t.TempDir()
	layoutPath, err := layout.Write(folder, empty.Index)
	if err != nil {
		t.Fatal(err)
	}
	if err := layoutPath.AppendIndex(index); err != nil {
		t.Fatal(err)
	}
	digest, err := index.Digest()
	if err != nil {
		t.Fatal(err)
	}
	imageSource := oci.Open(authn.NewMultiKeychain()).(bundle.ImageSource)
	// The blobs are read when the image is used, which may be after the test
	// has ended.
	image, err := imageSource.OpenImage(context.WithoutCancel(t.Context()), "oci:"+folder+"@"+digest.String(), platform)
	if err != nil {
		t.Fatal(err)
	}
	image.Name = repository + "@" + digest.String()
	return image
}
