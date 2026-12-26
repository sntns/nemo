//go:build integration

package main_test

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/client"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"

	"github.com/sntns/nemo/next/pkg/contract"
	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/driver/kubernetes"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/labels"
	"github.com/sntns/nemo/next/pkg/plugin"
	"github.com/sntns/nemo/next/pkg/target"
)

// testPod is the pod of the Job that the driver of a cluster makes of an operation. It runs
// without a cluster: each volume is one of the Docker, and each container has what the pod
// says of it.
type testPod struct {
	stack     *testStack
	operation driver.Operation
	podSpec   corev1.PodSpec
	// secrets are the entries of each Secret, by its name.
	secrets map[string]map[string][]byte
}

// podResult is how the installer of a pod ended.
type podResult struct {
	exitCode int64
	outputs  map[string][]byte
	// printed is what the installer printed for a person.
	printed string
}

// newPod starts an operation on a fake cluster, with the settings of the driver, and takes
// the pod from there.
func (stack *testStack) newPod(operation driver.Operation, settings string) *testPod {
	stack.t.Helper()
	fakeCluster := fake.NewClientset()
	kubernetesDriver, err := kubernetes.New(
		plugin.Config{
			Settings: plugin.Settings{
				Place: "installer.kubernetes",
				JSON:  json.RawMessage(settings),
			},
			Events: event.Discard,
		},
		kubernetes.WithClient(fakeCluster),
	)
	if err != nil {
		stack.t.Fatal(err)
	}
	if err := kubernetesDriver.Start(stack.t.Context(), operation); err != nil {
		stack.t.Fatal(err)
	}
	jobs, err := fakeCluster.BatchV1().Jobs("nemo").List(stack.t.Context(), metav1.ListOptions{})
	if err != nil {
		stack.t.Fatal(err)
	}
	secrets, err := fakeCluster.CoreV1().Secrets("nemo").List(stack.t.Context(), metav1.ListOptions{})
	if err != nil {
		stack.t.Fatal(err)
	}

	pod := &testPod{
		stack:     stack,
		operation: operation,
		podSpec:   jobs.Items[0].Spec.Template.Spec,
		secrets:   map[string]map[string][]byte{},
	}
	for _, secret := range secrets.Items {
		pod.secrets[secret.Name] = secret.Data
	}
	for _, volume := range pod.podSpec.Volumes {
		pod.createVolume(volume)
	}
	return pod
}

func (pod *testPod) formatVolumeName(volumeName string) string {
	return pod.stack.name + "-" + volumeName
}

// createVolume makes an emptyDir, which anyone can write in, or the folder of a Secret.
func (pod *testPod) createVolume(volume corev1.Volume) {
	pod.stack.t.Helper()
	ctx := pod.stack.t.Context()
	volumeName := pod.formatVolumeName(volume.Name)
	_, err := pod.stack.dockerClient.VolumeCreate(ctx, client.VolumeCreateOptions{
		Name:   volumeName,
		Labels: map[string]string{labels.Stack: pod.stack.name},
	})
	if err != nil {
		pod.stack.t.Fatal(err)
	}
	if volume.Secret == nil {
		pod.stack.runShellInVolume(volumeName, "chmod 777 /v")
		return
	}

	var archiveContent bytes.Buffer
	archive := tar.NewWriter(&archiveContent)
	for entryName, entryData := range pod.secrets[volume.Secret.SecretName] {
		header := &tar.Header{
			Name: entryName,
			Mode: 0o644,
			Size: int64(len(entryData)),
		}
		if err := archive.WriteHeader(header); err != nil {
			pod.stack.t.Fatal(err)
		}
		if _, err := archive.Write(entryData); err != nil {
			pod.stack.t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		pod.stack.t.Fatal(err)
	}
	// Docker writes in a volume through a container that has it, which need not run.
	createdContainer, err := pod.stack.dockerClient.ContainerCreate(ctx, client.ContainerCreateOptions{
		Config: &container.Config{
			Image:  busyboxImage,
			Labels: map[string]string{labels.Stack: pod.stack.name},
		},
		HostConfig: &container.HostConfig{
			Binds: []string{volumeName + ":/v"},
		},
	})
	if err != nil {
		pod.stack.t.Fatal(err)
	}
	_, err = pod.stack.dockerClient.CopyToContainer(ctx, createdContainer.ID, client.CopyToContainerOptions{
		DestinationPath: "/v",
		Content:         &archiveContent,
	})
	if err != nil {
		pod.stack.t.Fatal(err)
	}
	if _, err := pod.stack.dockerClient.ContainerRemove(ctx, createdContainer.ID, client.ContainerRemoveOptions{Force: true}); err != nil {
		pod.stack.t.Fatal(err)
	}
}

// startContainer starts a container of the pod, and returns its ID.
func (pod *testPod) startContainer(podContainer corev1.Container) string {
	pod.stack.t.Helper()
	config := &container.Config{
		Image:      getImageID(podContainer.Image),
		Entrypoint: podContainer.Command,
		Labels:     map[string]string{labels.Stack: pod.stack.name},
	}
	for _, variable := range podContainer.Env {
		secretReference := variable.ValueFrom.SecretKeyRef
		value := pod.secrets[secretReference.Name][secretReference.Key]
		config.Env = append(config.Env, variable.Name+"="+string(value))
	}
	hostConfig := &container.HostConfig{}
	if podContainer.SecurityContext != nil {
		config.User = "65532"
		hostConfig.ReadonlyRootfs = *podContainer.SecurityContext.ReadOnlyRootFilesystem
		hostConfig.CapDrop = []string{"ALL"}
		hostConfig.SecurityOpt = []string{"no-new-privileges"}
	}
	for _, volumeMount := range podContainer.VolumeMounts {
		hostConfig.Mounts = append(hostConfig.Mounts, mount.Mount{
			Type:     mount.TypeVolume,
			Source:   pod.formatVolumeName(volumeMount.Name),
			Target:   volumeMount.MountPath,
			ReadOnly: volumeMount.ReadOnly,
			VolumeOptions: &mount.VolumeOptions{
				Subpath: volumeMount.SubPath,
				NoCopy:  true,
			},
		})
	}

	createdContainer, err := pod.stack.dockerClient.ContainerCreate(pod.stack.t.Context(), client.ContainerCreateOptions{
		Config:     config,
		HostConfig: hostConfig,
	})
	if err != nil {
		pod.stack.t.Fatal(err)
	}
	_, err = pod.stack.dockerClient.ContainerStart(pod.stack.t.Context(), createdContainer.ID, client.ContainerStartOptions{})
	if err != nil {
		pod.stack.t.Fatal(err)
	}
	return createdContainer.ID
}

// startInstaller runs gill prepare to its end, then starts the installer, and returns its
// container.
func (pod *testPod) startInstaller() string {
	pod.stack.t.Helper()
	prepareID := pod.startContainer(pod.podSpec.InitContainers[0])
	exitCode := pod.stack.waitForExitCode(prepareID)
	if exitCode != 0 {
		pod.stack.t.Fatalf("expected gill prepare to end well, got %d: %s", exitCode, pod.stack.readContainerLogs(prepareID))
	}
	return pod.startContainer(pod.podSpec.Containers[0])
}

// waitForResult waits for the end of the installer, and reads its outputs in its logs.
func (pod *testPod) waitForResult(installerID string) podResult {
	pod.stack.t.Helper()
	exitCode := pod.stack.waitForExitCode(installerID)
	var runKey []byte
	for _, secretEntries := range pod.secrets {
		if secretEntries[contract.RunKeyEntry] != nil {
			runKey = secretEntries[contract.RunKeyEntry]
		}
	}
	outputReader := contract.NewOutputReader(runKey, pod.operation.RunID)
	installerLogs := pod.stack.readContainerLogs(installerID)
	var printed strings.Builder
	for line := range strings.Lines(installerLogs) {
		if contract.IsSealedOutput(line) {
			outputReader.AddLine(line)
		} else {
			printed.WriteString(line)
		}
	}
	outputs, lostOutputs := outputReader.CollectOutputs(slices.Collect(maps.Keys(pod.operation.Outputs)))
	if len(lostOutputs) > 0 {
		pod.stack.t.Errorf("expected every output, lost %v in\n%s", lostOutputs, installerLogs)
	}
	return podResult{
		exitCode: exitCode,
		outputs:  outputs,
		printed:  printed.String(),
	}
}

// gill deploys from a pod that has no socket, by the address of the Docker, and as a user
// who can do nothing.
func TestInstallInPod(t *testing.T) {
	t.Parallel()
	stack := newStack(t, "compose")
	web := stack.newSleepInstallation()
	web.outputs = map[string]string{"url": "http://web/${SECONDS}"}
	bridgeNetwork, err := stack.dockerClient.NetworkInspect(t.Context(), "bridge", client.NetworkInspectOptions{})
	if err != nil {
		t.Fatal(err)
	}
	dockerAddress := bridgeNetwork.Network.IPAM.Config[0].Gateway.String()
	operation := web.buildOperation("install")
	operation.Access = new(target.NewDockerAccess(target.Endpoint{Host: "tcp://" + dockerAddress + ":2375"}))
	pod := stack.newPod(operation, `{"namespace": "nemo"}`)

	result := pod.waitForResult(pod.startInstaller())

	if result.exitCode != 0 {
		t.Errorf("expected gill to end well, got %d and\n%s", result.exitCode, result.printed)
	}
	if string(result.outputs["url"]) != "http://web/3600" {
		t.Errorf("expected the output http://web/3600, got %q", result.outputs["url"])
	}
	if !strings.Contains(result.printed, `{"kind":"service","id":"web","status":"done","text":"1/1 running"`) {
		t.Errorf("expected gill to say that web runs, got\n%s", result.printed)
	}
	web.checkStatus("Ready")
}

// The installer of another tool writes in its inputs, is given the signals, and never sees
// the key of its outputs, which nemo reads whatever its code.
func TestForeignInstallerInPod(t *testing.T) {
	t.Parallel()
	gillImage, err := loadGillImage()
	if err != nil {
		t.Fatal(err)
	}
	toolImage, err := loadInstallerImage("nemo-test/tool:latest", "./testdata/tool")
	if err != nil {
		t.Fatal(err)
	}
	testCases := []struct {
		name           string
		environment    map[string]string
		isStopped      bool
		expectedOutput string
	}{
		{
			name:           "that ends by itself",
			environment:    map[string]string{},
			expectedOutput: "10G used",
		},
		{
			name:           "that is stopped",
			environment:    map[string]string{"WAITS": "1"},
			isStopped:      true,
			expectedOutput: "stopped",
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			stack := newStack(t, "compose")
			operation := driver.Operation{
				RunReference: driver.RunReference{
					Stack:        stack.name,
					Installation: "legacy",
					RunID:        "01RUN",
					Target:       target.Identity{Kind: "compose", ID: "test"},
				},
				Action:      "install",
				Modifies:    true,
				Image:       toolImage,
				Bundle:      []byte(`{"schemaVersion": "1.2.0", "name": "legacy", "version": "1.0.0", "invocationImages": [{"imageType": "docker", "image": "nemo-test/tool:latest"}]}`),
				Environment: testCase.environment,
				Files: map[string][]byte{
					"/cnab/app/porter/parameters/size": []byte("10G"),
				},
				Outputs: map[string]string{
					"size":  "/cnab/app/outputs/size",
					"other": "/cnab/app/outputs/other",
				},
			}
			pod := stack.newPod(operation, `{"namespace": "nemo", "gillImage": "`+gillImage+`"}`)

			installerID := pod.startInstaller()
			if testCase.isStopped {
				for !strings.Contains(stack.readContainerLogs(installerID), "size") {
					time.Sleep(100 * time.Millisecond)
				}
				if _, err := stack.dockerClient.ContainerStop(context.Background(), installerID, client.ContainerStopOptions{}); err != nil {
					t.Fatal(err)
				}
			}
			result := pod.waitForResult(installerID)

			if result.exitCode != 7 {
				t.Errorf("expected the code 7 of the installer, got %d", result.exitCode)
			}
			if len(result.outputs) != 1 {
				t.Errorf("expected the output size alone, got %q", result.outputs)
			}
			if string(result.outputs["size"]) != testCase.expectedOutput {
				t.Errorf("expected the output %q, got %q", testCase.expectedOutput, result.outputs["size"])
			}
			if result.printed != "size 10G used, the key is there: false\nbye\n" {
				t.Errorf("expected its two lines, got %q", result.printed)
			}
		})
	}
}
