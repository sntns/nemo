//go:build integration

package docker_test

import (
	"archive/tar"
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/google/go-containerregistry/pkg/name"
	"github.com/google/go-containerregistry/pkg/v1/empty"
	"github.com/google/go-containerregistry/pkg/v1/mutate"
	"github.com/google/go-containerregistry/pkg/v1/remote"
	"github.com/google/go-containerregistry/pkg/v1/tarball"

	"github.com/sntns/nemo/next/internal/dockerhost"
	"github.com/sntns/nemo/next/internal/testutil/registry"
	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/driver/docker"
	"github.com/sntns/nemo/next/pkg/driver/drivertest"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/plugin"
)

// startRegistry starts a registry until the test ends, and returns its name.
func startRegistry(t *testing.T) string {
	t.Helper()
	startedRegistry, err := registry.Start(t.Context(), testDaemon.Client, registry.Options{Port: testDaemon.Ports[0]})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := startedRegistry.Stop(); err != nil {
			t.Error(err)
		}
	})
	return startedRegistry.Host
}

func TestDriverOnRealDocker(t *testing.T) {
	registryHost := startRegistry(t)
	drivertest.TestDriver(t, drivertest.Harness{
		Open: func(t *testing.T) driver.Driver {
			dockerDriver, err := docker.Open(plugin.Config{
				Keychain: dockerhost.NewKeychain(),
				Events:   event.Discard,
			})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := dockerDriver.Close(); err != nil {
					t.Error(err)
				}
			})
			return dockerDriver
		},
		SucceedImage: pushInstallerImage(t, registryHost, "succeed", ""),
		FailImage:    pushInstallerImage(t, registryHost, "fail", ""),
		SleepImage:   pushInstallerImage(t, registryHost, "sleep", ""),
		MissingImage: registryHost + "/nemo-test/missing" + imageDigest,
	})
}

// The files of an installer have the mode 600, and it reads them whatever the way
// that its image names its user.
func TestStartGivesFilesToImageUserOnRealDocker(t *testing.T) {
	registryHost := startRegistry(t)
	for _, imageUser := range []string{"", "nonroot", "nonroot:nonroot", "65532", "65532:65532", "1000"} {
		t.Run("user "+imageUser, func(t *testing.T) {
			dockerDriver, err := docker.Open(plugin.Config{
				Keychain: dockerhost.NewKeychain(),
				Events:   event.Discard,
			})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := dockerDriver.Close(); err != nil {
					t.Error(err)
				}
			})
			operation := newOperation(pushInstallerImage(t, registryHost, "read", imageUser))
			operation.Outputs = nil
			t.Cleanup(func() {
				if err := dockerDriver.Remove(context.Background(), operation.RunReference); err != nil {
					t.Error(err)
				}
			})

			if err := dockerDriver.Start(t.Context(), operation); err != nil {
				t.Fatal(err)
			}
			exit, err := dockerDriver.Wait(t.Context(), operation.RunReference, nil)
			if err != nil {
				t.Fatal(err)
			}

			if exit.Code != 0 {
				t.Errorf("expected an installer that reads its bundle.json, got %+v", exit)
			}
		})
	}
}

// pushInstallerImage builds the image of testdata/installer with a mode and a user,
// pushes it, and returns its name@digest.
func pushInstallerImage(t *testing.T, registryHost string, mode string, imageUser string) string {
	t.Helper()
	programPath := filepath.Join(t.TempDir(), "installer")
	buildCommand := exec.CommandContext(t.Context(), "go", "build", "-o", programPath, "./testdata/installer")
	buildCommand.Env = append(os.Environ(), "GOOS=linux", "CGO_ENABLED=0")
	if buildOutput, err := buildCommand.CombinedOutput(); err != nil {
		t.Fatalf("%s: %v", buildOutput, err)
	}
	program, err := os.ReadFile(programPath)
	if err != nil {
		t.Fatal(err)
	}

	var layerArchive bytes.Buffer
	archiveWriter := tar.NewWriter(&layerArchive)
	files := []struct {
		name    string
		mode    int64
		content []byte
	}{
		{
			name:    "cnab/app/run",
			mode:    0o755,
			content: program,
		},
		{
			name:    "mode",
			mode:    0o644,
			content: []byte(mode),
		},
		{
			name:    "etc/passwd",
			mode:    0o644,
			content: []byte("root:x:0:0:root:/root:/sbin/nologin\nnonroot:x:65532:65532:nonroot:/:/sbin/nologin\n"),
		},
		{
			name:    "etc/group",
			mode:    0o644,
			content: []byte("root:x:0:\nnonroot:x:65532:\n"),
		},
	}
	for _, file := range files {
		header := &tar.Header{
			Name: file.name,
			Mode: file.mode,
			Size: int64(len(file.content)),
		}
		if err := archiveWriter.WriteHeader(header); err != nil {
			t.Fatal(err)
		}
		if _, err := archiveWriter.Write(file.content); err != nil {
			t.Fatal(err)
		}
	}
	if err := archiveWriter.Close(); err != nil {
		t.Fatal(err)
	}

	layer, err := tarball.LayerFromOpener(func() (io.ReadCloser, error) {
		return io.NopCloser(bytes.NewReader(layerArchive.Bytes())), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	image, err := mutate.AppendLayers(empty.Image, layer)
	if err != nil {
		t.Fatal(err)
	}
	imageConfig, err := image.ConfigFile()
	if err != nil {
		t.Fatal(err)
	}
	imageConfig.OS = "linux"
	imageConfig.Architecture = runtime.GOARCH
	imageConfig.Config.User = imageUser
	image, err = mutate.ConfigFile(image, imageConfig)
	if err != nil {
		t.Fatal(err)
	}

	imageTag, err := name.NewTag(registryHost + "/nemo-test/" + mode + ":1")
	if err != nil {
		t.Fatal(err)
	}
	if err := remote.Write(imageTag, image, remote.WithContext(t.Context())); err != nil {
		t.Fatal(err)
	}
	pushedDigest, err := image.Digest()
	if err != nil {
		t.Fatal(err)
	}
	return imageTag.Context().Digest(pushedDigest.String()).String()
}
