//go:build integration

package builtins_test

import (
	"archive/tar"
	"bytes"
	"crypto/rand"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/empty"
	"github.com/google/go-containerregistry/pkg/v1/layout"
	"github.com/google/go-containerregistry/pkg/v1/mutate"
	"github.com/google/go-containerregistry/pkg/v1/tarball"
	"github.com/google/go-containerregistry/pkg/v1/types"
)

// buildImageIndex builds an image of two platforms that has nothing but a program,
// at each of the paths, and runs the first.
func buildImageIndex(t *testing.T, programFolder, linkerFlags string, programPaths ...string) v1.ImageIndex {
	t.Helper()
	imageIndex := v1.ImageIndex(empty.Index)
	for _, architecture := range []string{"arm64", "amd64"} {
		programFile := filepath.Join(t.TempDir(), "run")
		buildCommand := exec.CommandContext(t.Context(), "go", "build", "-ldflags=-s -w "+linkerFlags, "-o", programFile, programFolder)
		buildCommand.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS=linux", "GOARCH="+architecture)
		buildOutput, err := buildCommand.CombinedOutput()
		if err != nil {
			t.Fatalf("building %s: %v: %s", programFolder, err, buildOutput)
		}
		program, err := os.ReadFile(programFile)
		if err != nil {
			t.Fatal(err)
		}

		var layerContent bytes.Buffer
		archive := tar.NewWriter(&layerContent)
		for _, programPath := range programPaths {
			header := &tar.Header{
				Name: programPath,
				Mode: 0o755,
				Size: int64(len(program)),
			}
			if err := archive.WriteHeader(header); err != nil {
				t.Fatal(err)
			}
			if _, err := archive.Write(program); err != nil {
				t.Fatal(err)
			}
		}
		if err := archive.Close(); err != nil {
			t.Fatal(err)
		}
		openLayer := func() (io.ReadCloser, error) {
			return io.NopCloser(bytes.NewReader(layerContent.Bytes())), nil
		}
		layer, err := tarball.LayerFromOpener(openLayer, tarball.WithMediaType(types.OCILayer))
		if err != nil {
			t.Fatal(err)
		}

		emptyImage := mutate.ConfigMediaType(mutate.MediaType(empty.Image, types.OCIManifestSchema1), types.OCIConfigJSON)
		image, err := mutate.AppendLayers(emptyImage, layer)
		if err != nil {
			t.Fatal(err)
		}
		layerConfig, err := image.ConfigFile()
		if err != nil {
			t.Fatal(err)
		}
		image, err = mutate.ConfigFile(image, &v1.ConfigFile{
			OS:           "linux",
			Architecture: architecture,
			RootFS:       layerConfig.RootFS,
			Config: v1.Config{
				Entrypoint: []string{"/" + programPaths[0]},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		imageIndex = mutate.AppendManifests(imageIndex, mutate.IndexAddendum{
			Add: image,
			Descriptor: v1.Descriptor{
				Platform: &v1.Platform{OS: "linux", Architecture: architecture},
			},
		})
	}
	return imageIndex
}

// writeImageLayout writes an image in a layout of its own, NAME.oci, as docker
// buildx build --output type=oci does, and returns the digest of its index. No image
// before had that digest: a Docker has to pull it.
func writeImageLayout(t *testing.T, folder, imageName string, imageIndex v1.ImageIndex) string {
	t.Helper()
	uniqueIndex := mutate.Annotations(imageIndex, map[string]string{
		"org.opencontainers.image.title":    imageName,
		"org.opencontainers.image.revision": rand.Text(),
	}).(v1.ImageIndex)
	layoutPath, err := layout.Write(filepath.Join(folder, imageName+".oci"), empty.Index)
	if err != nil {
		t.Fatal(err)
	}
	if err := layoutPath.AppendIndex(uniqueIndex); err != nil {
		t.Fatal(err)
	}
	digest, err := uniqueIndex.Digest()
	if err != nil {
		t.Fatal(err)
	}
	return digest.String()
}
