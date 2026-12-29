package oci

import (
	"errors"
	"io"
	"os"
	"strings"
	"testing"

	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/empty"
	"github.com/google/go-containerregistry/pkg/v1/mutate"
	"github.com/google/go-containerregistry/pkg/v1/random"
	"github.com/opencontainers/go-digest"

	"github.com/sntns/nemo/pkg/errdefs"
)

func TestOpenImage(t *testing.T) {
	bench := newTestBench(t)
	platformDigests := map[string]string{}
	serverIndex := v1.ImageIndex(empty.Index)
	for _, platformName := range []string{"linux/amd64", "linux/arm64/v8", "linux/arm/v7", "unknown/unknown"} {
		image, err := random.Image(64, 2)
		if err != nil {
			t.Fatal(err)
		}
		imageDigest, err := image.Digest()
		if err != nil {
			t.Fatal(err)
		}
		platform, err := v1.ParsePlatform(platformName)
		if err != nil {
			t.Fatal(err)
		}
		platformDigests[platformName] = imageDigest.String()
		serverIndex = mutate.AppendManifests(serverIndex, mutate.IndexAddendum{
			Add:        image,
			Descriptor: v1.Descriptor{Platform: platform},
		})
	}
	bench.writeLayout("server", serverIndex)
	bench.pushBundle("1.0.0", bench.registryAddress+"/shop/api")
	serverImage, err := bench.ResolveImage(t.Context(), bench.layoutAddress("server"))
	if err != nil {
		t.Fatal(err)
	}

	for name, repository := range map[string]string{
		"a layout":   bench.layoutAddress("server"),
		"a registry": bench.registryAddress + "/shop/api",
	} {
		address := repository + "@" + serverImage.Digest
		for platform, expectedDigest := range map[string]string{
			"linux/amd64":  platformDigests["linux/amd64"],
			"linux/arm64":  platformDigests["linux/arm64/v8"],
			"linux/arm/v7": platformDigests["linux/arm/v7"],
		} {
			t.Run(name+", "+platform, func(t *testing.T) {
				openedImage, err := bench.OpenImage(t.Context(), address, platform)
				if err != nil {
					t.Fatal(err)
				}
				if len(openedImage.Manifests) != 2 || openedImage.Manifests[0].Digest != serverImage.Digest || openedImage.Manifests[1].Digest != expectedDigest {
					t.Errorf("expected the manifest of the image and that of the platform, got %+v", openedImage.Manifests)
				}
				if len(openedImage.Layers) != 2 {
					t.Errorf("expected two layers, got %+v", openedImage.Layers)
				}
				for _, blob := range openedImage.Blobs() {
					reader, err := blob.Open()
					if err != nil {
						t.Fatal(err)
					}
					content, err := io.ReadAll(reader)
					reader.Close()
					if err != nil {
						t.Fatal(err)
					}
					if int64(len(content)) != blob.Size || digest.FromBytes(content).String() != blob.Digest {
						t.Errorf("expected the content of the digest %s, got another content", blob.Digest)
					}
				}
			})
		}

		t.Run(name+", a platform that it does not have", func(t *testing.T) {
			_, err := bench.OpenImage(t.Context(), address, "linux/riscv64")
			if !errors.Is(err, errdefs.ErrNotFound) || !strings.HasSuffix(err.Error(), "the image is available for linux/amd64, linux/arm64, linux/arm/v7, but not for linux/riscv64") {
				t.Errorf("expected an error with the platforms of the image, got %v", err)
			}
		})
	}

	// docker pull takes an image of one platform whatever it is, for an emulator.
	t.Run("an image of one platform", func(t *testing.T) {
		openedImage, err := bench.OpenImage(t.Context(), bench.layoutAddress("gill"), "linux/riscv64")
		if err != nil {
			t.Fatal(err)
		}
		if len(openedImage.Manifests) != 1 {
			t.Errorf("expected one manifest, got %+v", openedImage.Manifests)
		}
	})

	t.Run("an unknown digest", func(t *testing.T) {
		unknownDigest := digest.FromString("nothing").String()
		_, err := bench.OpenImage(t.Context(), bench.layoutAddress("gill")+"@"+unknownDigest, "linux/arm64")
		if !errors.Is(err, errdefs.ErrNotFound) {
			t.Errorf("expected errdefs.ErrNotFound, got %v", err)
		}
	})
}

func TestOpenImageWithADamagedLayer(t *testing.T) {
	bench := newTestBench(t)
	openedImage, err := bench.OpenImage(t.Context(), bench.layoutAddress("gill"), "linux/arm64")
	if err != nil {
		t.Fatal(err)
	}
	blobPath := bench.blobPath("gill", openedImage.Layers[0].Digest)
	content, err := os.ReadFile(blobPath)
	if err != nil {
		t.Fatal(err)
	}
	content[len(content)/2]++
	if err := os.WriteFile(blobPath, content, 0o600); err != nil {
		t.Fatal(err)
	}

	layer, err := openedImage.Layers[0].Open()
	if err != nil {
		t.Fatal(err)
	}
	defer layer.Close()
	if _, err := io.ReadAll(layer); !errors.Is(err, errdefs.ErrIntegrity) {
		t.Errorf("expected errdefs.ErrIntegrity, got %v", err)
	}
}

// An index may leave the platform to the config of each image, and have other
// indexes inside.
func TestOpenImageWithoutPlatformsInTheIndex(t *testing.T) {
	bench := newTestBench(t)
	armImage := newPlatformImage(t, "linux/arm64")
	amdImage := newPlatformImage(t, "linux/amd64")
	attestation := newPlatformImage(t, "unknown/unknown")
	armDigest, err := armImage.Digest()
	if err != nil {
		t.Fatal(err)
	}

	for name, test := range map[string]struct {
		index                 v1.ImageIndex
		expectedManifestCount int
	}{
		"flat": {
			index:                 newIndex(attestation, amdImage, armImage),
			expectedManifestCount: 2,
		},
		"nested": {
			index:                 newIndex(newIndex(amdImage), newIndex(attestation, armImage)),
			expectedManifestCount: 3,
		},
	} {
		t.Run(name, func(t *testing.T) {
			bench.writeLayout(name, test.index)
			indexDigest, err := test.index.Digest()
			if err != nil {
				t.Fatal(err)
			}

			openedImage, err := bench.OpenImage(t.Context(), bench.layoutAddress(name), "linux/arm64")
			if err != nil {
				t.Fatal(err)
			}
			if len(openedImage.Manifests) != test.expectedManifestCount {
				t.Fatalf("expected %d manifests, got %+v", test.expectedManifestCount, openedImage.Manifests)
			}
			firstManifest := openedImage.Manifests[0]
			lastManifest := openedImage.Manifests[test.expectedManifestCount-1]
			if firstManifest.Digest != indexDigest.String() || lastManifest.Digest != armDigest.String() {
				t.Errorf("expected the manifests from %s to %s, got from %s to %s", indexDigest, armDigest, firstManifest.Digest, lastManifest.Digest)
			}

			_, err = bench.OpenImage(t.Context(), bench.layoutAddress(name), "linux/riscv64")
			if !errors.Is(err, errdefs.ErrNotFound) || !strings.HasSuffix(err.Error(), "the image is available for linux/amd64, linux/arm64, but not for linux/riscv64") {
				t.Errorf("expected an error with the platforms of the image, got %v", err)
			}
		})
	}

	t.Run("an attestation alone", func(t *testing.T) {
		bench.writeLayout("attestation", newIndex(attestation))
		_, err := bench.OpenImage(t.Context(), bench.layoutAddress("attestation"), "linux/arm64")
		if !errors.Is(err, errdefs.ErrNotFound) || !strings.HasSuffix(err.Error(), "the index does not contain any image") {
			t.Errorf("expected an error for an index without image, got %v", err)
		}
	})
}

// newPlatformImage returns an image whose config has the platform.
func newPlatformImage(t *testing.T, platformName string) v1.Image {
	t.Helper()
	platform, err := v1.ParsePlatform(platformName)
	if err != nil {
		t.Fatal(err)
	}
	image, err := random.Image(64, 1)
	if err != nil {
		t.Fatal(err)
	}
	config, err := image.ConfigFile()
	if err != nil {
		t.Fatal(err)
	}
	platformConfig := config.DeepCopy()
	platformConfig.OS = platform.OS
	platformConfig.Architecture = platform.Architecture
	platformConfig.Variant = platform.Variant
	platformImage, err := mutate.ConfigFile(image, platformConfig)
	if err != nil {
		t.Fatal(err)
	}
	return platformImage
}

func newIndex(manifests ...mutate.Appendable) v1.ImageIndex {
	index := v1.ImageIndex(empty.Index)
	for _, manifest := range manifests {
		index = mutate.AppendManifests(index, mutate.IndexAddendum{Add: manifest})
	}
	return index
}
