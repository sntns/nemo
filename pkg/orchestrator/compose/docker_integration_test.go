//go:build integration

package compose_test

import (
	"cmp"
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"

	"github.com/sntns/nemo/pkg/labels"
	"github.com/sntns/nemo/pkg/orchestrator/compose"
	"github.com/sntns/nemo/pkg/plugin"
	"github.com/sntns/nemo/pkg/target"
)

const busyboxImage = "busybox:1.37"

// dockerEnv is a Docker where the stacks shop and blog are the test's.
type dockerEnv struct {
	t            *testing.T
	dockerClient client.APIClient
}

func newDockerEnv(t *testing.T) *dockerEnv {
	t.Helper()
	env := &dockerEnv{
		t:            t,
		dockerClient: testDaemon.Client,
	}
	env.removeAll()
	t.Cleanup(env.removeAll)
	return env
}

// isTestName says that a test made what has this name.
func isTestName(name string) bool {
	name = strings.TrimPrefix(name, "/")
	return strings.HasPrefix(name, "shop") || strings.HasPrefix(name, "blog")
}

// removeAll removes what the tests make.
func (env *dockerEnv) removeAll() {
	env.t.Helper()
	ctx := context.Background()
	containers, err := env.dockerClient.ContainerList(ctx, client.ContainerListOptions{All: true})
	if err != nil {
		env.t.Fatal(err)
	}
	for _, containerSummary := range containers.Items {
		if !isTestName(containerSummary.Names[0]) {
			continue
		}
		if _, err := env.dockerClient.ContainerRemove(ctx, containerSummary.ID, client.ContainerRemoveOptions{Force: true}); err != nil {
			env.t.Fatal(err)
		}
	}
	networks, err := env.dockerClient.NetworkList(ctx, client.NetworkListOptions{})
	if err != nil {
		env.t.Fatal(err)
	}
	for _, networkSummary := range networks.Items {
		if !isTestName(networkSummary.Name) {
			continue
		}
		if _, err := env.dockerClient.NetworkRemove(ctx, networkSummary.ID, client.NetworkRemoveOptions{}); err != nil {
			env.t.Fatal(err)
		}
	}
	volumes, err := env.dockerClient.VolumeList(ctx, client.VolumeListOptions{})
	if err != nil {
		env.t.Fatal(err)
	}
	for _, foundVolume := range volumes.Items {
		if !isTestName(foundVolume.Name) {
			continue
		}
		if _, err := env.dockerClient.VolumeRemove(ctx, foundVolume.Name, client.VolumeRemoveOptions{}); err != nil {
			env.t.Fatal(err)
		}
	}
}

func (env *dockerEnv) openStack(stackName string) *compose.Orchestrator {
	env.t.Helper()
	openedOrchestrator, err := compose.Open(plugin.Config{Stack: stackName})
	if err != nil {
		env.t.Fatal(err)
	}
	env.t.Cleanup(func() { _ = openedOrchestrator.Close() })
	return openedOrchestrator.(*compose.Orchestrator)
}

// newContainerOptions describes the container of a service as gill does, on a network
// if one is given. A service without a stack is what a person runs by hand.
func newContainerOptions(networkName string, service target.Attachment) client.ContainerCreateOptions {
	options := client.ContainerCreateOptions{
		Name: cmp.Or(service.Stack, "shop-by-hand") + "-" + service.Service + "-1",
		Config: &container.Config{
			Image: busyboxImage,
			Cmd:   []string{"sleep", "100000"},
		},
		HostConfig: &container.HostConfig{},
	}
	if service.Stack != "" {
		options.Config.Labels = map[string]string{
			labels.Stack:        service.Stack,
			labels.Installation: service.Installation,
			labels.Bundle:       service.Installation,
			labels.Service:      service.Service,
			labels.Orchestrator: compose.Name,
		}
	}
	if networkName != "" {
		options.HostConfig.NetworkMode = container.NetworkMode(networkName)
		options.NetworkingConfig = &network.NetworkingConfig{
			EndpointsConfig: map[string]*network.EndpointSettings{
				networkName: {Aliases: []string{service.Service}},
			},
		}
	}
	return options
}

// formatPrintCommand returns a command that prints lines, and goes on unless it is a
// job.
func formatPrintCommand(lines string, isJob bool) []string {
	command := "printf '" + strings.ReplaceAll(lines, "\n", `\n`) + "'"
	if !isJob {
		command += "; exec sleep 100000"
	}
	return []string{"sh", "-c", command}
}

func (env *dockerEnv) createContainer(options client.ContainerCreateOptions) string {
	env.t.Helper()
	createdContainer, err := env.dockerClient.ContainerCreate(env.t.Context(), options)
	if err != nil {
		env.t.Fatal(err)
	}
	return createdContainer.ID
}

func (env *dockerEnv) startContainer(containerID string) {
	env.t.Helper()
	if _, err := env.dockerClient.ContainerStart(env.t.Context(), containerID, client.ContainerStartOptions{}); err != nil {
		env.t.Fatal(err)
	}
}

func (env *dockerEnv) runContainer(options client.ContainerCreateOptions) string {
	env.t.Helper()
	containerID := env.createContainer(options)
	env.startContainer(containerID)
	return containerID
}

// runContainerToEnd runs a container that ends by itself.
func (env *dockerEnv) runContainerToEnd(options client.ContainerCreateOptions) string {
	env.t.Helper()
	containerID := env.runContainer(options)
	env.waitForExit(containerID)
	return containerID
}

func (env *dockerEnv) waitForExit(containerID string) {
	env.t.Helper()
	wait := env.dockerClient.ContainerWait(env.t.Context(), containerID, client.ContainerWaitOptions{
		Condition: container.WaitConditionNotRunning,
	})
	select {
	case <-wait.Result:
	case err := <-wait.Error:
		env.t.Fatal(err)
	}
}

func (env *dockerEnv) killContainer(containerID string) {
	env.t.Helper()
	noGracePeriod := 0
	if _, err := env.dockerClient.ContainerStop(env.t.Context(), containerID, client.ContainerStopOptions{Timeout: &noGracePeriod}); err != nil {
		env.t.Fatal(err)
	}
}

func (env *dockerEnv) removeContainer(containerID string) {
	env.t.Helper()
	if _, err := env.dockerClient.ContainerRemove(env.t.Context(), containerID, client.ContainerRemoveOptions{Force: true}); err != nil {
		env.t.Fatal(err)
	}
}

// logEventsOnFailure prints what Docker did since now, if the test fails.
func (env *dockerEnv) logEventsOnFailure() {
	env.t.Helper()
	startTime := time.Now()
	env.t.Cleanup(func() {
		if !env.t.Failed() {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		eventStream := env.dockerClient.Events(ctx, client.EventsListOptions{
			Since: startTime.Format(time.RFC3339Nano),
			Until: time.Now().Format(time.RFC3339Nano),
		})
		for {
			select {
			case dockerEvent := <-eventStream.Messages:
				env.t.Logf("%s %s %s %s %v", time.Unix(0, dockerEvent.TimeNano).Format(time.StampMicro), dockerEvent.Type, dockerEvent.Action, dockerEvent.Actor.ID, dockerEvent.Actor.Attributes)
			case err := <-eventStream.Err:
				if !errors.Is(err, io.EOF) {
					env.t.Logf("reading the events of Docker: %v", err)
				}
				return
			}
		}
	})
}

func (env *dockerEnv) inspectContainer(containerID string) container.InspectResponse {
	env.t.Helper()
	result, err := env.dockerClient.ContainerInspect(env.t.Context(), containerID, client.ContainerInspectOptions{})
	if err != nil {
		env.t.Fatal(err)
	}
	return result.Container
}

func (env *dockerEnv) inspectNetwork(composeOrchestrator *compose.Orchestrator, declaredNetwork target.Network) target.NetworkInspection {
	env.t.Helper()
	inspections, err := composeOrchestrator.InspectNetworks(env.t.Context(), []target.Network{declaredNetwork})
	if err != nil {
		env.t.Fatal(err)
	}
	return inspections[0]
}
