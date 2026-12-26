package compose

import (
	"context"
	"errors"
	"io"
	"slices"
	"strings"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"

	"github.com/sntns/nemo/next/pkg/docker"
	"github.com/sntns/nemo/next/pkg/event"
)

// fakeDocker is a Docker that records what changes its containers and its
// networks.
type fakeDocker struct {
	client.APIClient
	calls []string
	// networkUses is how many removals of a network it refuses, for the network
	// is in use.
	networkUses int
	// containers are what a list of the containers returns, unless it fails with
	// listContainersError.
	containers          []container.Summary
	listContainersError error
	// networks are what a list of the networks returns.
	networks []network.Summary
	// inspectedContainers has what the inspection of a container returns, by its ID.
	// Another container has an empty configuration.
	inspectedContainers map[string]container.InspectResponse
	// createdHosts has the host configuration of each container that was created.
	createdHosts []*container.HostConfig
	// createNetworkErrors are the errors of the next creations of a network.
	createNetworkErrors []error
	// logs are what a container printed, or nothing if it keeps no logs.
	logs io.ReadCloser
}

const newContainerID = "0000000000000000000000000000new0"

func newDeployer(apiClient client.APIClient, events event.Sink) *Deployer {
	return &Deployer{
		dockerClient: docker.New(apiClient),
		events:       events,
	}
}

func (f *fakeDocker) ContainerCreate(_ context.Context, options client.ContainerCreateOptions) (client.ContainerCreateResult, error) {
	f.calls = append(f.calls, "create "+options.Name)
	f.createdHosts = append(f.createdHosts, options.HostConfig)
	return client.ContainerCreateResult{ID: newContainerID}, nil
}

func (f *fakeDocker) ContainerStart(_ context.Context, containerID string, _ client.ContainerStartOptions) (client.ContainerStartResult, error) {
	f.calls = append(f.calls, "start "+containerID)
	return client.ContainerStartResult{}, nil
}

func (f *fakeDocker) ContainerStop(_ context.Context, containerID string, _ client.ContainerStopOptions) (client.ContainerStopResult, error) {
	f.calls = append(f.calls, "stop "+containerID)
	return client.ContainerStopResult{}, nil
}

func (f *fakeDocker) ContainerRemove(_ context.Context, containerID string, options client.ContainerRemoveOptions) (client.ContainerRemoveResult, error) {
	call := "remove " + containerID
	if options.RemoveVolumes {
		call += " and its volumes"
	}
	f.calls = append(f.calls, call)
	return client.ContainerRemoveResult{}, nil
}

func (f *fakeDocker) ContainerRename(_ context.Context, containerID string, options client.ContainerRenameOptions) (client.ContainerRenameResult, error) {
	f.calls = append(f.calls, "rename "+containerID+" "+options.NewName)
	return client.ContainerRenameResult{}, nil
}

func (f *fakeDocker) ContainerInspect(_ context.Context, containerID string, _ client.ContainerInspectOptions) (client.ContainerInspectResult, error) {
	inspectedContainer, ok := f.inspectedContainers[containerID]
	if ok {
		return client.ContainerInspectResult{Container: inspectedContainer}, nil
	}
	return client.ContainerInspectResult{
		Container: container.InspectResponse{
			Config:          &container.Config{},
			HostConfig:      &container.HostConfig{},
			State:           &container.State{Status: container.StateCreated},
			NetworkSettings: &container.NetworkSettings{},
		},
	}, nil
}

func (f *fakeDocker) ContainerList(_ context.Context, _ client.ContainerListOptions) (client.ContainerListResult, error) {
	return client.ContainerListResult{Items: f.containers}, f.listContainersError
}

func (f *fakeDocker) ImageInspect(context.Context, string, ...client.ImageInspectOption) (client.ImageInspectResult, error) {
	return client.ImageInspectResult{}, nil
}

func (f *fakeDocker) ContainerLogs(_ context.Context, _ string, _ client.ContainerLogsOptions) (client.ContainerLogsResult, error) {
	if f.logs == nil {
		return nil, io.ErrUnexpectedEOF
	}
	return f.logs, nil
}

func (f *fakeDocker) NetworkCreate(_ context.Context, name string, options client.NetworkCreateOptions) (client.NetworkCreateResult, error) {
	f.calls = append(f.calls, "create network "+name+" "+options.Driver)
	if len(f.createNetworkErrors) > 0 {
		err := f.createNetworkErrors[0]
		f.createNetworkErrors = f.createNetworkErrors[1:]
		return client.NetworkCreateResult{}, err
	}
	return client.NetworkCreateResult{ID: "new"}, nil
}

func (f *fakeDocker) NetworkConnect(_ context.Context, networkID string, options client.NetworkConnectOptions) (client.NetworkConnectResult, error) {
	call := "connect " + options.Container + " to " + networkID
	if options.EndpointConfig != nil {
		call += " as " + strings.Join(options.EndpointConfig.Aliases, ", ")
	}
	f.calls = append(f.calls, call)
	return client.NetworkConnectResult{}, nil
}

func (f *fakeDocker) NetworkDisconnect(_ context.Context, networkID string, options client.NetworkDisconnectOptions) (client.NetworkDisconnectResult, error) {
	f.calls = append(f.calls, "disconnect "+options.Container+" from "+networkID)
	// A former answer to ContainerList does not change.
	f.containers = slices.Clone(f.containers)
	for i := range f.containers {
		if f.containers[i].ID == options.Container {
			f.containers[i].NetworkSettings = nil
		}
	}
	return client.NetworkDisconnectResult{}, nil
}

func (f *fakeDocker) NetworkRemove(_ context.Context, networkID string, _ client.NetworkRemoveOptions) (client.NetworkRemoveResult, error) {
	f.calls = append(f.calls, "remove network "+networkID)
	if f.networkUses > 0 {
		f.networkUses--
		return client.NetworkRemoveResult{}, errors.New("network shop_default has active endpoints")
	}
	return client.NetworkRemoveResult{}, nil
}

func (f *fakeDocker) NetworkList(context.Context, client.NetworkListOptions) (client.NetworkListResult, error) {
	return client.NetworkListResult{Items: f.networks}, nil
}

// count returns how many calls start so.
func (f *fakeDocker) count(prefix string) int {
	matching := slices.DeleteFunc(slices.Clone(f.calls), func(call string) bool {
		return !strings.HasPrefix(call, prefix)
	})
	return len(matching)
}
