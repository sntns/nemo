//go:build integration

package main_test

import (
	"context"
	"encoding/hex"
	"fmt"
	"maps"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/swarm"
	"github.com/moby/moby/client"

	"github.com/sntns/nemo/next/internal/bus"
	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/driver/docker"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/labels"
	"github.com/sntns/nemo/next/pkg/plugin"
	"github.com/sntns/nemo/next/pkg/target"
)

// These tests run gill as nemo does. The Docker of DOCKER_HOST has busybox:1.37, is a
// manager of a Swarm, and can be spared.

// testStack is a stack of its own. nemo's own code gives its installers what they need, and
// the docker driver runs them.
type testStack struct {
	t                *testing.T
	dockerClient     client.APIClient
	orchestratorName string
	name             string
	dockerDriver     driver.Driver
	events           *event.Recorder
	eventBus         *bus.Bus
	runCount         int
}

func newStack(t *testing.T, orchestratorName string) *testStack {
	t.Helper()
	dockerClient, err := client.New(client.FromEnv)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = dockerClient.Close() })

	nameSuffix := []byte{byte(rand.IntN(256)), byte(rand.IntN(256)), byte(rand.IntN(256))}
	stack := &testStack{
		t:                t,
		dockerClient:     dockerClient,
		orchestratorName: orchestratorName,
		name:             "nx" + hex.EncodeToString(nameSuffix),
		events:           &event.Recorder{},
	}
	stack.eventBus = bus.New(stack.events, stack.name, "up", time.Now)
	stack.dockerDriver, err = docker.Open(plugin.Config{
		Stack:    stack.name,
		Endpoint: target.Endpoint{Host: os.Getenv("DOCKER_HOST")},
		Keychain: authn.DefaultKeychain,
		Events:   stack.eventBus,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = stack.dockerDriver.Close() })
	t.Cleanup(stack.removeAll)
	return stack
}

// testOnBothOrchestrators runs a test on compose, and on Swarm.
func testOnBothOrchestrators(t *testing.T, test func(t *testing.T, stack *testStack)) {
	t.Helper()
	t.Parallel()
	for _, orchestratorName := range []string{"compose", "swarm"} {
		t.Run(orchestratorName, func(t *testing.T) {
			t.Parallel()
			test(t, newStack(t, orchestratorName))
		})
	}
}

// stackFilter selects what has the label of the stack.
func (stack *testStack) stackFilter() client.Filters {
	return client.Filters{}.Add("label", labels.Stack+"="+stack.name)
}

// removeAll removes all that has the label of the stack.
func (stack *testStack) removeAll() {
	ctx := context.Background()
	services, _ := stack.dockerClient.ServiceList(ctx, client.ServiceListOptions{Filters: stack.stackFilter()})
	for _, service := range services.Items {
		_, _ = stack.dockerClient.ServiceRemove(ctx, service.ID, client.ServiceRemoveOptions{})
	}
	// The containers of a service go a moment after it.
	for range 60 {
		containers, _ := stack.dockerClient.ContainerList(ctx, client.ContainerListOptions{
			All:     true,
			Filters: stack.stackFilter(),
		})
		if len(containers.Items) == 0 {
			break
		}
		for _, containerSummary := range containers.Items {
			_, _ = stack.dockerClient.ContainerRemove(ctx, containerSummary.ID, client.ContainerRemoveOptions{
				Force:         true,
				RemoveVolumes: true,
			})
		}
		time.Sleep(500 * time.Millisecond)
	}
	configs, _ := stack.dockerClient.ConfigList(ctx, client.ConfigListOptions{Filters: stack.stackFilter()})
	for _, config := range configs.Items {
		_, _ = stack.dockerClient.ConfigRemove(ctx, config.ID, client.ConfigRemoveOptions{})
	}
	secrets, _ := stack.dockerClient.SecretList(ctx, client.SecretListOptions{Filters: stack.stackFilter()})
	for _, secret := range secrets.Items {
		_, _ = stack.dockerClient.SecretRemove(ctx, secret.ID, client.SecretRemoveOptions{})
	}
	volumes, _ := stack.dockerClient.VolumeList(ctx, client.VolumeListOptions{Filters: stack.stackFilter()})
	for _, volume := range volumes.Items {
		_, _ = stack.dockerClient.VolumeRemove(ctx, volume.Name, client.VolumeRemoveOptions{})
	}
	// Swarm releases a network a moment after its last task.
	for range 60 {
		networks, _ := stack.dockerClient.NetworkList(ctx, client.NetworkListOptions{Filters: stack.stackFilter()})
		if len(networks.Items) == 0 {
			break
		}
		for _, network := range networks.Items {
			_, _ = stack.dockerClient.NetworkRemove(ctx, network.ID, client.NetworkRemoveOptions{})
		}
		time.Sleep(500 * time.Millisecond)
	}
}

// getDefaultNetworkName returns the name of the network that the services of the stack are
// on.
func (stack *testStack) getDefaultNetworkName() string {
	return stack.name + "_default"
}

// createDefaultNetwork makes the network of the stack, as nemo does.
func (stack *testStack) createDefaultNetwork() {
	stack.t.Helper()
	options := client.NetworkCreateOptions{
		Labels: map[string]string{labels.Stack: stack.name},
	}
	if stack.orchestratorName == "swarm" {
		options.Driver = "overlay"
	}
	if _, err := stack.dockerClient.NetworkCreate(stack.t.Context(), stack.getDefaultNetworkName(), options); err != nil {
		stack.t.Fatal(err)
	}
}

// formatEvents returns what the runs of the stack told so far, one event a line.
func (stack *testStack) formatEvents() string {
	var lines []string
	for _, recordedEvent := range stack.events.Events() {
		line := strings.Join([]string{
			string(recordedEvent.Kind),
			recordedEvent.Resource,
			string(recordedEvent.Status),
			recordedEvent.Text,
		}, " ")
		lines = append(lines, strings.TrimSpace(line))
	}
	return strings.Join(lines, "\n")
}

// listServiceContainers returns the containers of a service that run or, with all, those
// that ended too.
func (stack *testStack) listServiceContainers(serviceName string, all bool) []container.InspectResponse {
	stack.t.Helper()
	containers, err := stack.dockerClient.ContainerList(stack.t.Context(), client.ContainerListOptions{
		All:     all,
		Filters: stack.stackFilter().Add("label", labels.Service+"="+serviceName),
	})
	if err != nil {
		stack.t.Fatal(err)
	}
	var serviceContainers []container.InspectResponse
	for _, containerSummary := range containers.Items {
		result, err := stack.dockerClient.ContainerInspect(stack.t.Context(), containerSummary.ID, client.ContainerInspectOptions{})
		if err != nil {
			stack.t.Fatal(err)
		}
		serviceContainers = append(serviceContainers, result.Container)
	}
	return serviceContainers
}

// getRunningContainer returns the only container of a service that runs.
func (stack *testStack) getRunningContainer(serviceName string) container.InspectResponse {
	stack.t.Helper()
	serviceContainers := stack.listServiceContainers(serviceName, false)
	if len(serviceContainers) != 1 {
		stack.t.Fatalf("expected %s to have one container, got %d", serviceName, len(serviceContainers))
	}
	return serviceContainers[0]
}

// getLastContainerID returns the ID of the last container of a service, which may have
// ended.
func (stack *testStack) getLastContainerID(serviceName string) string {
	stack.t.Helper()
	lastCreation := ""
	lastContainerID := ""
	for _, serviceContainer := range stack.listServiceContainers(serviceName, true) {
		if serviceContainer.Created > lastCreation {
			lastCreation = serviceContainer.Created
			lastContainerID = serviceContainer.ID
		}
	}
	return lastContainerID
}

func (stack *testStack) getSwarmService(serviceName string) swarm.Service {
	stack.t.Helper()
	result, err := stack.dockerClient.ServiceInspect(stack.t.Context(), stack.name+"_"+serviceName, client.ServiceInspectOptions{})
	if err != nil {
		stack.t.Fatal(err)
	}
	return result.Service
}

// updateSwarmService changes a service as a person does.
func (stack *testStack) updateSwarmService(service swarm.Service) {
	stack.t.Helper()
	_, err := stack.dockerClient.ServiceUpdate(stack.t.Context(), service.ID, client.ServiceUpdateOptions{
		Version: service.Version,
		Spec:    service.Spec,
	})
	if err != nil {
		stack.t.Fatal(err)
	}
}

// removeService removes a service as a person does.
func (stack *testStack) removeService(serviceName string) {
	stack.t.Helper()
	if stack.orchestratorName == "swarm" {
		_, err := stack.dockerClient.ServiceRemove(stack.t.Context(), stack.name+"_"+serviceName, client.ServiceRemoveOptions{})
		if err != nil {
			stack.t.Fatal(err)
		}
		return
	}
	containerID := stack.getRunningContainer(serviceName).ID
	if _, err := stack.dockerClient.ContainerRemove(stack.t.Context(), containerID, client.ContainerRemoveOptions{Force: true}); err != nil {
		stack.t.Fatal(err)
	}
}

// readServiceLogs returns what the last container of a service printed.
func (stack *testStack) readServiceLogs(serviceName string) string {
	stack.t.Helper()
	return stack.readContainerLogs(stack.getLastContainerID(serviceName))
}

func (stack *testStack) readContainerLogs(containerID string) string {
	stack.t.Helper()
	logs, err := stack.dockerClient.ContainerLogs(stack.t.Context(), containerID, client.ContainerLogsOptions{
		ShowStdout: true,
		ShowStderr: true,
	})
	if err != nil {
		stack.t.Fatal(err)
	}
	defer logs.Close()
	var printed strings.Builder
	if _, err := stdcopy.StdCopy(&printed, &printed, logs); err != nil {
		stack.t.Fatal(err)
	}
	return printed.String()
}

// listContainers returns the labels of the containers of the stack, by their names.
func (stack *testStack) listContainers() map[string]map[string]string {
	stack.t.Helper()
	containers, err := stack.dockerClient.ContainerList(stack.t.Context(), client.ContainerListOptions{
		All:     true,
		Filters: stack.stackFilter(),
	})
	if err != nil {
		stack.t.Fatal(err)
	}
	foundLabels := map[string]map[string]string{}
	for _, containerSummary := range containers.Items {
		foundLabels[containerSummary.Names[0]] = containerSummary.Labels
	}
	return foundLabels
}

// listSwarmServices returns the labels of the Swarm services of the stack, by their names.
func (stack *testStack) listSwarmServices() map[string]map[string]string {
	stack.t.Helper()
	services, err := stack.dockerClient.ServiceList(stack.t.Context(), client.ServiceListOptions{Filters: stack.stackFilter()})
	if err != nil {
		stack.t.Fatal(err)
	}
	foundLabels := map[string]map[string]string{}
	for _, service := range services.Items {
		foundLabels[service.Spec.Name] = service.Spec.Labels
	}
	return foundLabels
}

// listConfigs returns the labels of the configs of the stack, by their names.
func (stack *testStack) listConfigs() map[string]map[string]string {
	stack.t.Helper()
	configs, err := stack.dockerClient.ConfigList(stack.t.Context(), client.ConfigListOptions{Filters: stack.stackFilter()})
	if err != nil {
		stack.t.Fatal(err)
	}
	foundLabels := map[string]map[string]string{}
	for _, config := range configs.Items {
		foundLabels[config.Spec.Name] = config.Spec.Labels
	}
	return foundLabels
}

// listSecrets returns the labels of the secrets of the stack, by their names.
func (stack *testStack) listSecrets() map[string]map[string]string {
	stack.t.Helper()
	secrets, err := stack.dockerClient.SecretList(stack.t.Context(), client.SecretListOptions{Filters: stack.stackFilter()})
	if err != nil {
		stack.t.Fatal(err)
	}
	foundLabels := map[string]map[string]string{}
	for _, secret := range secrets.Items {
		foundLabels[secret.Spec.Name] = secret.Spec.Labels
	}
	return foundLabels
}

// listVolumes returns the labels of the volumes of the stack, by their names.
func (stack *testStack) listVolumes() map[string]map[string]string {
	stack.t.Helper()
	volumes, err := stack.dockerClient.VolumeList(stack.t.Context(), client.VolumeListOptions{Filters: stack.stackFilter()})
	if err != nil {
		stack.t.Fatal(err)
	}
	foundLabels := map[string]map[string]string{}
	for _, volume := range volumes.Items {
		foundLabels[volume.Name] = volume.Labels
	}
	return foundLabels
}

// listNetworkNames returns the names of the networks of the stack, sorted.
func (stack *testStack) listNetworkNames() []string {
	stack.t.Helper()
	networks, err := stack.dockerClient.NetworkList(stack.t.Context(), client.NetworkListOptions{Filters: stack.stackFilter()})
	if err != nil {
		stack.t.Fatal(err)
	}
	var networkNames []string
	for _, network := range networks.Items {
		networkNames = append(networkNames, network.Name)
	}
	slices.Sort(networkNames)
	return networkNames
}

// checkNoServiceLeft fails if the stack has a container or a Swarm service.
func (stack *testStack) checkNoServiceLeft() {
	stack.t.Helper()
	if containers := stack.listContainers(); len(containers) > 0 {
		stack.t.Errorf("expected no container, got %q", slices.Sorted(maps.Keys(containers)))
	}
	if services := stack.listSwarmServices(); len(services) > 0 {
		stack.t.Errorf("expected no Swarm service, got %q", slices.Sorted(maps.Keys(services)))
	}
}

// runShell runs a command in a container of its own, and returns what it prints. A port and
// a folder are looked at from there, for the Docker may be on another machine.
func (stack *testStack) runShell(command string, hostConfig *container.HostConfig) string {
	stack.t.Helper()
	createdContainer, err := stack.dockerClient.ContainerCreate(stack.t.Context(), client.ContainerCreateOptions{
		Config: &container.Config{
			Image:  busyboxImage,
			Cmd:    []string{"sh", "-c", command},
			Labels: map[string]string{labels.Stack: stack.name},
		},
		HostConfig: hostConfig,
	})
	if err != nil {
		stack.t.Fatal(err)
	}
	defer func() {
		_, _ = stack.dockerClient.ContainerRemove(context.Background(), createdContainer.ID, client.ContainerRemoveOptions{Force: true})
	}()
	if _, err := stack.dockerClient.ContainerStart(stack.t.Context(), createdContainer.ID, client.ContainerStartOptions{}); err != nil {
		stack.t.Fatal(err)
	}
	stack.waitForExitCode(createdContainer.ID)
	return stack.readContainerLogs(createdContainer.ID)
}

func (stack *testStack) waitForExitCode(containerID string) int64 {
	stack.t.Helper()
	wait := stack.dockerClient.ContainerWait(stack.t.Context(), containerID, client.ContainerWaitOptions{})
	select {
	case response := <-wait.Result:
		return response.StatusCode
	case err := <-wait.Error:
		stack.t.Fatal(err)
	}
	return -1
}

// runShellInVolume runs a command with a volume at /v.
func (stack *testStack) runShellInVolume(volumeName, command string) string {
	stack.t.Helper()
	return stack.runShell(command, &container.HostConfig{
		Binds: []string{volumeName + ":/v"},
	})
}

// requestPort returns what a published port answers.
func (stack *testStack) requestPort(port string) string {
	stack.t.Helper()
	return stack.runShell("wget -q -O - http://127.0.0.1:"+port+"/", &container.HostConfig{
		NetworkMode: "host",
	})
}

var usedPortCount atomic.Int32

// newPort returns a port that no other test takes.
func newPort() string {
	return fmt.Sprint(20000 + usedPortCount.Add(1))
}
