package swarm

import (
	"context"
	"fmt"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/swarm"
	"github.com/moby/moby/client"

	"github.com/sntns/nemo/next/pkg/installer"
	"github.com/sntns/nemo/next/pkg/labels"
)

// listServicesByName returns the services of the installation, by their name in
// the project.
func (d *Deployer) listServicesByName(ctx context.Context, project *installer.Project) (map[string]swarm.Service, error) {
	services, err := d.listServices(ctx, filterByInstallation(project))
	if err != nil {
		return nil, err
	}
	servicesByName := map[string]swarm.Service{}
	for _, existingService := range services {
		servicesByName[existingService.Spec.Labels[labels.Service]] = existingService
	}
	return servicesByName, nil
}

// listServices returns the services that the filters select, with the number of
// tasks that each one runs.
func (d *Deployer) listServices(ctx context.Context, filters client.Filters) ([]swarm.Service, error) {
	listResult, err := d.dockerClient.API().ServiceList(ctx, client.ServiceListOptions{
		Filters: filters,
		Status:  true,
	})
	if err != nil {
		return nil, fmt.Errorf("listing services: %w", err)
	}
	return listResult.Items, nil
}

// listTasks returns the tasks of a service, with the former ones that Swarm still
// has.
func (d *Deployer) listTasks(ctx context.Context, serviceID string) ([]swarm.Task, error) {
	listResult, err := d.dockerClient.API().TaskList(ctx, client.TaskListOptions{
		Filters: client.Filters{}.Add("service", serviceID),
	})
	if err != nil {
		return nil, fmt.Errorf("listing tasks: %w", err)
	}
	return listResult.Items, nil
}

// listCurrentTasks returns the tasks that Swarm created from the current spec
// of a service. For a job, they are the tasks of its last run.
func (d *Deployer) listCurrentTasks(ctx context.Context, serviceID string) ([]swarm.Task, error) {
	listResult, err := d.dockerClient.API().TaskList(ctx, client.TaskListOptions{
		Filters: client.Filters{}.Add("service", serviceID).Add("_up-to-date", "true"),
	})
	if err != nil {
		return nil, fmt.Errorf("listing tasks: %w", err)
	}
	return listResult.Items, nil
}

// listNetworkIDs returns the ID of each network of the target by its name.
func (d *Deployer) listNetworkIDs(ctx context.Context, project *installer.Project) (map[string]string, error) {
	networks, err := d.dockerClient.NetworkList(ctx, client.Filters{})
	if err != nil {
		return nil, err
	}
	networkIDs := map[string]string{}
	for _, network := range networks {
		networkIDs[network.Name] = network.ID
	}

	// Swarm has its own networks host and bridge, which NetworkList does not
	// show.
	for _, networkConfig := range project.Compose.Networks {
		if container.NetworkMode(networkConfig.Name).IsUserDefined() {
			continue
		}
		inspectResult, err := d.dockerClient.API().NetworkInspect(ctx, networkConfig.Name, client.NetworkInspectOptions{
			Scope: "swarm",
		})
		if err != nil {
			return nil, fmt.Errorf("network %s: %w", networkConfig.Name, err)
		}
		networkIDs[networkConfig.Name] = inspectResult.Network.ID
	}
	return networkIDs, nil
}

// filterByInstallation selects what the installation created.
func filterByInstallation(project *installer.Project) client.Filters {
	return client.Filters{}.Add("label", labels.Stack+"="+project.Stack, labels.Installation+"="+project.Name)
}
