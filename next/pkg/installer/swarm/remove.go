package swarm

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/api/types/swarm"
	"github.com/moby/moby/client"

	"github.com/sntns/nemo/next/pkg/docker"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/installer"
	"github.com/sntns/nemo/next/pkg/labels"
)

// serviceIDLabel is the label that Swarm puts on a container, with the ID of its
// service.
const serviceIDLabel = "com.docker.swarm.service.id"

// Swarm releases a network a moment after the last tasks on it have ended. gill
// tries to remove the network every networkReleaseInterval, for
// networkReleaseTimeout.
const (
	networkReleaseTimeout  = 30 * time.Second
	networkReleaseInterval = time.Second
)

// removeServices removes services and waits until their tasks have ended. It
// removes them all at once, as docker stack rm does.
func (d *Deployer) removeServices(ctx context.Context, project *installer.Project, existingServices map[string]swarm.Service) error {
	stoppingServices := map[string]swarm.Service{} // by their ID
	for _, serviceName := range slices.Sorted(maps.Keys(existingServices)) {
		existingService := existingServices[serviceName]
		stoppingServices[existingService.ID] = existingService
		d.emitStep(formatServiceResource(&existingService.Spec), event.Working, "stopping")
		_, err := d.dockerClient.API().ServiceRemove(ctx, existingService.ID, client.ServiceRemoveOptions{})
		if err != nil && !docker.IsNotFound(err) {
			return d.failStoppingServices(stoppingServices, fmt.Errorf("removing service %s: %w", existingService.Spec.Name, err))
		}
	}

	for len(stoppingServices) > 0 {
		runningServiceIDs := map[string]bool{}

		tasks, err := d.dockerClient.API().TaskList(ctx, client.TaskListOptions{Filters: filterByInstallation(project)})
		if err != nil {
			return d.failStoppingServices(stoppingServices, fmt.Errorf("listing tasks: %w", err))
		}
		nodes, err := d.dockerClient.API().NodeList(ctx, client.NodeListOptions{})
		if err != nil {
			return d.failStoppingServices(stoppingServices, fmt.Errorf("listing nodes: %w", err))
		}
		// Ignore the tasks of a node that is down: it does not report their end.
		downNodeIDs := map[string]bool{}
		for _, node := range nodes.Items {
			if node.Status.State == swarm.NodeStateDown {
				downNodeIDs[node.ID] = true
			}
		}
		for _, task := range tasks.Items {
			if !hasTaskEnded(task) && task.NodeID != "" && !downNodeIDs[task.NodeID] {
				runningServiceIDs[task.ServiceID] = true
			}
		}

		// On this machine, a container still uses the networks and the volumes
		// of its service for a moment after the end of its task.
		containers, err := d.dockerClient.ContainerList(ctx, filterByInstallation(project))
		if err != nil {
			return d.failStoppingServices(stoppingServices, err)
		}
		for _, containerSummary := range containers {
			serviceID := containerSummary.Labels[serviceIDLabel]
			_, isStopping := stoppingServices[serviceID]
			if !isStopping || containerSummary.State == container.StateDead {
				continue
			}
			runningServiceIDs[serviceID] = true
			// If Docker crashed, Swarm has forgotten this container and never
			// removes it.
			if containerSummary.State == container.StateExited || containerSummary.State == container.StateCreated {
				_ = d.dockerClient.ContainerRemove(ctx, containerSummary.ID) //nolint:errcheck // Swarm may be removing it too
			}
		}

		for _, serviceID := range slices.Sorted(maps.Keys(stoppingServices)) {
			if !runningServiceIDs[serviceID] {
				existingService := stoppingServices[serviceID]
				d.emitStep(formatServiceResource(&existingService.Spec), event.Done, "removed")
				delete(stoppingServices, serviceID)
			}
		}
		if len(stoppingServices) == 0 {
			return nil
		}
		select {
		case <-ctx.Done():
			serviceNames := []string{}
			for _, existingService := range stoppingServices {
				serviceNames = append(serviceNames, formatServiceName(&existingService.Spec))
			}
			slices.Sort(serviceNames)
			return d.failStoppingServices(stoppingServices, fmt.Errorf("still waiting for %s to stop: %w", strings.Join(serviceNames, ", "), context.Cause(ctx)))
		case <-time.After(pollInterval):
		}
	}
	return nil
}

// failStoppingServices emits the failure of the step of each service that is still
// stopping, and returns the error.
func (d *Deployer) failStoppingServices(stoppingServices map[string]swarm.Service, err error) error {
	for _, serviceID := range slices.Sorted(maps.Keys(stoppingServices)) {
		existingService := stoppingServices[serviceID]
		d.emitStep(formatServiceResource(&existingService.Spec), event.StatusFromError(err), err.Error())
	}
	return err
}

// removeConfigs removes the configs that the installation created, except
// keptConfigs.
func (d *Deployer) removeConfigs(ctx context.Context, project *installer.Project, keptConfigs []swarm.ConfigSpec) error {
	keptConfigNames := []string{}
	for _, keptConfig := range keptConfigs {
		keptConfigNames = append(keptConfigNames, keptConfig.Name)
	}
	ownConfigs, err := d.dockerClient.API().ConfigList(ctx, client.ConfigListOptions{Filters: filterByInstallation(project)})
	if err != nil {
		return fmt.Errorf("listing configs: %w", err)
	}
	for _, ownConfig := range ownConfigs.Items {
		if slices.Contains(keptConfigNames, ownConfig.Spec.Name) {
			continue
		}
		resource := "config:" + ownConfig.Spec.Name
		_, err := d.dockerClient.API().ConfigRemove(ctx, ownConfig.ID, client.ConfigRemoveOptions{})
		if err != nil && !docker.IsNotFound(err) {
			if !docker.IsInUse(err) {
				return fmt.Errorf("removing config %s: %w", ownConfig.Spec.Name, err)
			}
			d.emitStep(resource, event.Unchanged, "kept, still used by a service")
			continue
		}
		d.emitStep(resource, event.Done, "removed")
	}
	return nil
}

// removeSecrets removes the secrets that the installation created, except
// keptSecrets.
func (d *Deployer) removeSecrets(ctx context.Context, project *installer.Project, keptSecrets []swarm.SecretSpec) error {
	keptSecretNames := []string{}
	for _, keptSecret := range keptSecrets {
		keptSecretNames = append(keptSecretNames, keptSecret.Name)
	}
	ownSecrets, err := d.dockerClient.API().SecretList(ctx, client.SecretListOptions{Filters: filterByInstallation(project)})
	if err != nil {
		return fmt.Errorf("listing secrets: %w", err)
	}
	for _, ownSecret := range ownSecrets.Items {
		if slices.Contains(keptSecretNames, ownSecret.Spec.Name) {
			continue
		}
		resource := "secret:" + ownSecret.Spec.Name
		_, err := d.dockerClient.API().SecretRemove(ctx, ownSecret.ID, client.SecretRemoveOptions{})
		if err != nil && !docker.IsNotFound(err) {
			if !docker.IsInUse(err) {
				return fmt.Errorf("removing secret %s: %w", ownSecret.Spec.Name, err)
			}
			d.emitStep(resource, event.Unchanged, "kept, still used by a service")
			continue
		}
		d.emitStep(resource, event.Done, "removed")
	}
	return nil
}

// removeNetworks removes the networks that the installation created, except
// keptNetworks. It keeps a network that a service still uses: the last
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
// service is still on it.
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

		services, err := d.listServices(ctx, client.Filters{})
		if err != nil {
			d.emitStep(resource, event.Unchanged, "kept: nemo could not check whether the network is still in use")
			return nil
		}
		isUsedByService := false
		for _, existingService := range services {
			for _, attachment := range existingService.Spec.TaskTemplate.Networks {
				if attachment.Target == existingNetwork.ID || attachment.Target == existingNetwork.Name {
					isUsedByService = true
				}
			}
		}
		if isUsedByService || time.Now().After(deadline) {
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
