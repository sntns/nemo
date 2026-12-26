package compose

import (
	"context"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"

	"github.com/sntns/nemo/next/pkg/installer"
	"github.com/sntns/nemo/next/pkg/labels"
)

// listContainersByService returns the containers of the installation by the
// name of their service.
func (d *Deployer) listContainersByService(ctx context.Context, project *installer.Project) (map[string][]container.Summary, error) {
	containers, err := d.dockerClient.ContainerList(ctx, filterByInstallation(project))
	if err != nil {
		return nil, err
	}
	containersByService := map[string][]container.Summary{}
	for _, containerSummary := range containers {
		serviceName := containerSummary.Labels[labels.Service]
		containersByService[serviceName] = append(containersByService[serviceName], containerSummary)
	}
	return containersByService, nil
}

// listNetworkIDs returns the ID of each network of the target by its name.
func (d *Deployer) listNetworkIDs(ctx context.Context) (map[string]string, error) {
	networks, err := d.dockerClient.NetworkList(ctx, client.Filters{})
	if err != nil {
		return nil, err
	}
	networkIDs := map[string]string{}
	for _, network := range networks {
		networkIDs[network.Name] = network.ID
	}
	return networkIDs, nil
}

// filterByInstallation selects what the installation created.
func filterByInstallation(project *installer.Project) client.Filters {
	return client.Filters{}.Add("label", labels.Stack+"="+project.Stack, labels.Installation+"="+project.Name)
}
