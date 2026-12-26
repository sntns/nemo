package compose

import (
	"context"
	"maps"
	"slices"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"
	"golang.org/x/sync/errgroup"

	"github.com/sntns/nemo/next/pkg/docker"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/installer"
	"github.com/sntns/nemo/next/pkg/labels"
)

// Docker releases a network a moment after the last container has left it. gill
// tries to remove the network every networkReleaseInterval, for
// networkReleaseTimeout.
const (
	networkReleaseTimeout  = 30 * time.Second
	networkReleaseInterval = time.Second
)

// removeServices removes the containers of services. It starts with the
// services that the project does not have any more. Then it removes a service
// before the services that it depends on.
//
// The anonymous volumes stay, those of a job included, as with docker compose down
// without --volumes.
func (d *Deployer) removeServices(ctx context.Context, project *installer.Project, containersByService map[string][]container.Summary) error {
	serviceNamesDependentsFirst := slices.Concat(project.ServiceLevels...)
	slices.Reverse(serviceNamesDependentsFirst)
	serviceNames := []string{}
	for _, serviceName := range slices.Sorted(maps.Keys(containersByService)) {
		if !slices.Contains(serviceNamesDependentsFirst, serviceName) {
			serviceNames = append(serviceNames, serviceName)
		}
	}
	serviceNames = append(serviceNames, serviceNamesDependentsFirst...)

	for _, serviceName := range serviceNames {
		containers := containersByService[serviceName]
		if len(containers) == 0 {
			continue
		}
		resource := formatServiceResource(serviceName, installer.IsJob(project.Compose.Services[serviceName]))
		d.emitStep(resource, event.Working, "stopping")
		removeGroup, removeCtx := errgroup.WithContext(ctx)
		for _, containerSummary := range containers {
			removeGroup.Go(func() error {
				return d.removeContainer(removeCtx, containerSummary.ID, false)
			})
		}
		if err := removeGroup.Wait(); err != nil {
			d.emitStep(resource, event.StatusFromError(err), err.Error())
			return err
		}
		d.emitStep(resource, event.Done, "removed")
	}
	return nil
}

// removeNetworks removes the networks that the installation created, except
// keptNetworks. It keeps a network that a container still uses: the last
// installation of the stack that uses it removes it.
func (d *Deployer) removeNetworks(ctx context.Context, project *installer.Project, keptNetworks []docker.NetworkSpec) error {
	keptNetworkNames := []string{}
	for _, keptNetwork := range keptNetworks {
		keptNetworkNames = append(keptNetworkNames, keptNetwork.Name)
	}
	ownNetworks, err := d.dockerClient.NetworkList(ctx, filterByInstallation(project))
	if err != nil {
		return err
	}
	for _, ownNetwork := range ownNetworks {
		if slices.Contains(keptNetworkNames, ownNetwork.Name) {
			continue
		}
		if err := d.removeNetwork(ctx, ownNetwork); err != nil {
			return err
		}
	}
	return nil
}

// removeUnusedStackNetworks removes the networks that another installation of the
// stack created, if nothing uses them any more. There are such networks only when
// gill runs without nemo, because nemo creates the networks of a stack itself.
func (d *Deployer) removeUnusedStackNetworks(ctx context.Context, project *installer.Project, networkSpecs []docker.NetworkSpec) error {
	stackLabels := map[string]string{labels.Stack: project.Stack}
	for _, networkSpec := range networkSpecs {
		existingNetwork, err := d.dockerClient.NetworkFind(ctx, networkSpec.Name)
		if err != nil {
			return err
		}
		if existingNetwork == nil || !docker.HasLabels(existingNetwork.Labels, stackLabels) {
			continue
		}
		if err := d.removeNetwork(ctx, *existingNetwork); err != nil {
			return err
		}
	}
	return nil
}

// removeNetwork removes a network. It keeps the network, without an error, if a
// container is still on it.
func (d *Deployer) removeNetwork(ctx context.Context, existingNetwork network.Summary) error {
	resource := "network:" + existingNetwork.Name
	deadline := time.Now().Add(networkReleaseTimeout)
	for {
		err := d.dockerClient.NetworkRemove(ctx, &existingNetwork)
		if err == nil {
			d.emitStep(resource, event.Done, "removed")
			return nil
		}
		if !docker.IsInUse(err) {
			return err
		}

		containers, err := d.dockerClient.ContainerList(ctx, client.Filters{}.Add("network", existingNetwork.ID))
		if err != nil {
			d.emitStep(resource, event.Unchanged, "kept: nemo could not check whether the network is still in use")
			return nil
		}
		if len(containers) > 0 || time.Now().After(deadline) {
			d.emitStep(resource, event.Unchanged, "kept, still in use")
			return nil
		}

		select {
		case <-ctx.Done():
			d.emitStep(resource, event.Unchanged, "kept: nemo could not check whether the network is still in use")
			return nil
		case <-time.After(networkReleaseInterval):
		}
	}
}
