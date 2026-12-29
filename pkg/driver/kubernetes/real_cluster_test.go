//go:build integration

package kubernetes_test

import (
	"archive/tar"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"testing"

	"github.com/google/go-containerregistry/pkg/name"
	"github.com/google/go-containerregistry/pkg/v1/empty"
	"github.com/google/go-containerregistry/pkg/v1/mutate"
	"github.com/google/go-containerregistry/pkg/v1/remote"
	"github.com/google/go-containerregistry/pkg/v1/tarball"

	"github.com/sntns/nemo/internal/testutil/cluster"
	"github.com/sntns/nemo/internal/testutil/registry"
	"github.com/sntns/nemo/pkg/driver"
	"github.com/sntns/nemo/pkg/driver/drivertest"
	"github.com/sntns/nemo/pkg/driver/kubernetes"
	"github.com/sntns/nemo/pkg/event"
	"github.com/sntns/nemo/pkg/plugin"
)

const (
	gillFolder      = "../../../cmd/gill"
	installerFolder = "../docker/testdata/installer"
)

func TestDriverOnRealCluster(t *testing.T) {
	startedRegistry, err := registry.Start(t.Context(), testDaemon.Client, registry.Options{Port: testDaemon.Ports[0]})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := startedRegistry.Stop(); err != nil {
			t.Error(err)
		}
	})
	startedCluster, err := cluster.Start(t.Context(), testDaemon.Client, testDaemon.Ports[1])
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := startedCluster.Stop(); err != nil {
			t.Error(err)
		}
	})

	registryHost := startedRegistry.Host
	kubeconfigFile := filepath.Join(t.TempDir(), "kubeconfig")
	if err := os.WriteFile(kubeconfigFile, startedCluster.Kubeconfig, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KUBECONFIG", kubeconfigFile)
	settings, err := json.Marshal(kubernetes.Settings{
		Namespace: "default",
		GillImage: pushProgramImage(t, registryHost, "gill", gillFolder, "gill", nil),
	})
	if err != nil {
		t.Fatal(err)
	}
	drivertest.TestDriver(t, drivertest.Harness{
		Open: func(t *testing.T) driver.Driver {
			kubernetesDriver, err := kubernetes.Open(plugin.Config{
				Settings: plugin.Settings{
					Place: "installer.kubernetes",
					JSON:  settings,
				},
				Events: event.Discard,
			})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := kubernetesDriver.Close(); err != nil {
					t.Error(err)
				}
			})
			return kubernetesDriver
		},
		SucceedImage: pushInstallerImage(t, registryHost, "succeed"),
		FailImage:    pushInstallerImage(t, registryHost, "fail"),
		SleepImage:   pushInstallerImage(t, registryHost, "sleep"),
		MissingImage: registryHost + "/nemo-test/missing" + imageDigest,
	})
}

// pushInstallerImage pushes the image of an installer that does what mode says.
func pushInstallerImage(t *testing.T, registryHost string, mode string) string {
	t.Helper()
	return pushProgramImage(t, registryHost, mode, installerFolder, "cnab/app/run", map[string]string{"mode": mode})
}

// pushProgramImage builds a program for the cluster, pushes an image that has it at
// programPath, beside some text files, and returns the name@digest of the image.
func pushProgramImage(t *testing.T, registryHost string, imageName string, programFolder string, programPath string, textFiles map[string]string) string {
	t.Helper()
	builtProgram := filepath.Join(t.TempDir(), imageName)
	buildCommand := exec.CommandContext(t.Context(), "go", "build", "-ldflags=-s -w", "-o", builtProgram, programFolder)
	buildCommand.Env = append(os.Environ(), "GOOS=linux", "CGO_ENABLED=0")
	if buildOutput, err := buildCommand.CombinedOutput(); err != nil {
		t.Fatalf("%s: %v", buildOutput, err)
	}
	program, err := os.ReadFile(builtProgram)
	if err != nil {
		t.Fatal(err)
	}

	var layerArchive bytes.Buffer
	archiveWriter := tar.NewWriter(&layerArchive)
	writeFile := func(filePath string, mode int64, content []byte) {
		header := &tar.Header{
			Name: filePath,
			Mode: mode,
			Size: int64(len(content)),
		}
		if err := archiveWriter.WriteHeader(header); err != nil {
			t.Fatal(err)
		}
		if _, err := archiveWriter.Write(content); err != nil {
			t.Fatal(err)
		}
	}
	writeFile(programPath, 0o755, program)
	for filePath, content := range textFiles {
		writeFile(filePath, 0o644, []byte(content))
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
	imageConfig.Architecture = goruntime.GOARCH
	image, err = mutate.ConfigFile(image, imageConfig)
	if err != nil {
		t.Fatal(err)
	}

	imageTag, err := name.NewTag(registryHost + "/nemo-test/" + imageName + ":1")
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
