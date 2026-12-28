package swarm

import (
	"context"
	"errors"
	"io"

	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/api/types/swarm"
	"github.com/moby/moby/client"

	"github.com/sntns/nemo/next/pkg/docker"
	"github.com/sntns/nemo/next/pkg/event"
)

// fakeDocker is the manager of a Swarm that has one service, and one network.
type fakeDocker struct {
	client.APIClient
	calls []string
	// getService returns the service when it is looked at, or nil if there is none.
	getService func() *swarm.Service
	// getTasks returns the tasks of the service. currentOnly leaves out those of its
	// former specs.
	getTasks func(currentOnly bool) []swarm.Task
	// listServicesError, listNodesError and removeServiceError are the errors of
	// these requests.
	listServicesError  error
	listNodesError     error
	removeServiceError error
	// networkUses is how many removals of the network it refuses, for the network is
	// in use.
	networkUses int
	// serviceWrites is how many updates of the service it refuses, for Swarm has
	// changed the service since it was looked at.
	serviceWrites int
	// networks are what a list of the networks returns.
	networks []network.Summary
	// inspectedNetwork is what a look at a network returns.
	inspectedNetwork network.Inspect
	// logs are what a task printed, or nothing if its machine keeps no logs.
	logs io.ReadCloser
}

func newDeployer(apiClient client.APIClient, events event.Sink) *Deployer {
	return &Deployer{
		dockerClient: docker.New(apiClient),
		events:       events,
	}
}

func (f *fakeDocker) ServiceList(_ context.Context, _ client.ServiceListOptions) (client.ServiceListResult, error) {
	if f.listServicesError != nil {
		return client.ServiceListResult{}, f.listServicesError
	}
	service := f.getService()
	if service == nil {
		return client.ServiceListResult{}, nil
	}
	return client.ServiceListResult{Items: []swarm.Service{*service}}, nil
}

func (f *fakeDocker) ServiceCreate(_ context.Context, options client.ServiceCreateOptions) (client.ServiceCreateResult, error) {
	f.calls = append(f.calls, "create "+options.Spec.Name)
	return client.ServiceCreateResult{ID: "new"}, nil
}

func (f *fakeDocker) ServiceUpdate(_ context.Context, serviceID string, options client.ServiceUpdateOptions) (client.ServiceUpdateResult, error) {
	call := "update " + serviceID
	if options.Spec.TaskTemplate.ForceUpdate > 0 {
		call += " and restart it"
	}
	if options.EncodedRegistryAuth != "" {
		call += " with a login"
	}
	f.calls = append(f.calls, call)
	if f.serviceWrites > 0 {
		f.serviceWrites--
		return client.ServiceUpdateResult{}, errors.New("rpc error: code = Unknown desc = update out of sequence")
	}
	return client.ServiceUpdateResult{}, nil
}

func (f *fakeDocker) ServiceRemove(_ context.Context, serviceID string, _ client.ServiceRemoveOptions) (client.ServiceRemoveResult, error) {
	f.calls = append(f.calls, "remove "+serviceID)
	return client.ServiceRemoveResult{}, f.removeServiceError
}

func (f *fakeDocker) NodeList(context.Context, client.NodeListOptions) (client.NodeListResult, error) {
	return client.NodeListResult{}, f.listNodesError
}

func (f *fakeDocker) ContainerList(context.Context, client.ContainerListOptions) (client.ContainerListResult, error) {
	return client.ContainerListResult{}, nil
}

func (f *fakeDocker) TaskList(_ context.Context, options client.TaskListOptions) (client.TaskListResult, error) {
	currentOnly := len(options.Filters["_up-to-date"]) > 0
	return client.TaskListResult{Items: f.getTasks(currentOnly)}, nil
}

func (f *fakeDocker) TaskLogs(_ context.Context, _ string, _ client.TaskLogsOptions) (client.TaskLogsResult, error) {
	if f.logs == nil {
		return nil, io.ErrUnexpectedEOF
	}
	return f.logs, nil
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

func (f *fakeDocker) NetworkInspect(context.Context, string, client.NetworkInspectOptions) (client.NetworkInspectResult, error) {
	return client.NetworkInspectResult{Network: f.inspectedNetwork}, nil
}

func newExistingNetwork() network.Summary {
	return network.Summary{Network: network.Network{ID: "4f2a", Name: "shop_default"}}
}
