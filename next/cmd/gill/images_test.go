//go:build integration

package main_test

import (
	"archive/tar"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"github.com/google/go-containerregistry/pkg/name"
	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/empty"
	"github.com/google/go-containerregistry/pkg/v1/mutate"
	"github.com/google/go-containerregistry/pkg/v1/tarball"
	"github.com/moby/moby/client"
)

const busyboxImage = "busybox:1.37"

// loadGillImage loads the gill of this tree, once for all the tests.
var loadGillImage = sync.OnceValues(func() (string, error) {
	return loadInstallerImage("nemo-test/gill:latest", ".")
})

// loadInstallerImage gives the Docker an image that has nothing but an installer, as the
// Dockerfile of gill puts it, and returns it by its digest.
func loadInstallerImage(imageName, programFolder string) (string, error) {
	program, err := buildLinuxProgram(programFolder)
	if err != nil {
		return "", err
	}
	image, err := newInstallerImage(program)
	if err != nil {
		return "", err
	}
	tag, err := name.NewTag(imageName)
	if err != nil {
		return "", err
	}
	var savedImage bytes.Buffer
	if err := tarball.Write(tag, image, &savedImage); err != nil {
		return "", err
	}

	dockerClient, err := client.New(client.FromEnv)
	if err != nil {
		return "", err
	}
	defer func() { _ = dockerClient.Close() }()
	loadProgress, err := dockerClient.ImageLoad(context.Background(), &savedImage)
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(io.Discard, loadProgress); err != nil {
		return "", err
	}
	loadedImage, err := dockerClient.ImageInspect(context.Background(), imageName)
	if err != nil {
		return "", err
	}
	repository, _, _ := strings.Cut(imageName, ":")
	return repository + "@" + loadedImage.ID, nil
}

func buildLinuxProgram(programFolder string) ([]byte, error) {
	folder, err := os.MkdirTemp("", "gill")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(folder) }()
	programFile := filepath.Join(folder, "run")
	buildCommand := exec.Command("go", "build", "-o", programFile, programFolder)
	buildCommand.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS=linux", "GOARCH="+runtime.GOARCH)
	buildOutput, err := buildCommand.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("building %s: %w: %s", programFolder, err, buildOutput)
	}
	return os.ReadFile(programFile)
}

func newInstallerImage(program []byte) (v1.Image, error) {
	var layerContent bytes.Buffer
	archive := tar.NewWriter(&layerContent)
	programHeader := &tar.Header{
		Name: "cnab/app/run",
		Mode: 0o755,
		Size: int64(len(program)),
	}
	if err := archive.WriteHeader(programHeader); err != nil {
		return nil, err
	}
	if _, err := archive.Write(program); err != nil {
		return nil, err
	}
	linkHeader := &tar.Header{
		Typeflag: tar.TypeSymlink,
		Name:     "gill",
		Linkname: "/cnab/app/run",
	}
	if err := archive.WriteHeader(linkHeader); err != nil {
		return nil, err
	}
	if err := archive.Close(); err != nil {
		return nil, err
	}
	layer, err := tarball.LayerFromOpener(func() (io.ReadCloser, error) {
		return io.NopCloser(bytes.NewReader(layerContent.Bytes())), nil
	})
	if err != nil {
		return nil, err
	}

	image, err := mutate.AppendLayers(empty.Image, layer)
	if err != nil {
		return nil, err
	}
	layerConfig, err := image.ConfigFile()
	if err != nil {
		return nil, err
	}
	return mutate.ConfigFile(image, &v1.ConfigFile{
		OS:           "linux",
		Architecture: runtime.GOARCH,
		RootFS: v1.RootFS{
			Type:    "layers",
			DiffIDs: layerConfig.RootFS.DiffIDs,
		},
	})
}

// getImageID returns the ID of an image that loadInstallerImage loaded: the older store of
// Docker does not know it by name@digest.
func getImageID(image string) string {
	_, imageID, _ := strings.Cut(image, "@")
	return imageID
}
