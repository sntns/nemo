package swarm

import (
	"cmp"
	"context"
	"errors"
	"fmt"

	"github.com/moby/moby/api/types/swarm"
	"github.com/moby/moby/client"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/labels"
	"github.com/sntns/nemo/next/pkg/target"
)

// RecreateNetwork stops the services that are on the network, creates it again
// and starts the services on the new one. They must stop because Swarm does not
// remove a network that a service names, and because a node keeps a network
// until its last task on it has ended. A job runs again. If a step fails, it
// puts the former network and its services back.
func (cluster *Orchestrator) RecreateNetwork(ctx context.Context, declaredNetwork target.Network) error {
	dockerClient, err := cluster.connect()
	if err != nil {
		return err
	}
	formerNetwork, err := dockerClient.NetworkFind(ctx, declaredNetwork.Name)
	if err != nil {
		return err
	}
	if formerNetwork == nil {
		return cluster.CreateNetwork(ctx, declaredNetwork)
	}
	if formerNetwork.Labels[labels.Stack] != cluster.stackName {
		return errdefs.Errorf(errdefs.ErrPrecondition, "network %s does not belong to stack %s", declaredNetwork.Name, cluster.stackName)
	}

	allServices, err := cluster.listSwarmServices(ctx, client.Filters{})
	if err != nil {
		return err
	}
	services := findServicesOnNetwork(allServices, formerNetwork.ID)
	for _, service := range services {
		if service.Spec.Labels[labels.Stack] != cluster.stackName {
			serviceName := cmp.Or(service.Spec.Labels[labels.Service], service.Spec.Name)
			return errdefs.Errorf(errdefs.ErrConflict, "network %s is used by %s, which does not belong to stack %s", declaredNetwork.Name, serviceName, cluster.stackName)
		}
	}

	attachedContainers, err := cluster.listAttachedContainers(ctx)
	if err != nil {
		return err
	}
	for _, container := range attachedContainers {
		if container.networkID == formerNetwork.ID {
			return errdefs.Errorf(errdefs.ErrConflict, "network %s is used by %s, which does not belong to stack %s", declaredNetwork.Name, container.description, cluster.stackName)
		}
	}

	// The order matters: stop the services, wait for their tasks to end, and only
	// then take the services off the network. Swarm forgets the tasks that are
	// ending if their service changes again.
	var stoppedServices []swarm.Service
	for _, service := range services {
		// If stopService fails, Swarm may have stopped the service all the same: it
		// is started again with the others.
		stoppedServices = append(stoppedServices, service)
		if err := cluster.stopService(ctx, service.ID); err != nil {
			err = fmt.Errorf("stopping %s: %w", service.Spec.Name, err)
			return errors.Join(err, cluster.reconnectServices(ctx, declaredNetwork.Name, formerNetwork.ID, formerNetwork.ID, stoppedServices))
		}
	}
	if err := cluster.waitForTasksOfStoppedServices(ctx, stoppedServices, declaredNetwork.Name); err != nil {
		return errors.Join(err, cluster.reconnectServices(ctx, declaredNetwork.Name, formerNetwork.ID, formerNetwork.ID, stoppedServices))
	}
	for _, service := range stoppedServices {
		if err := cluster.disconnectServiceFromNetwork(ctx, service.ID, formerNetwork.ID); err != nil {
			err = fmt.Errorf("disconnecting %s from network %s: %w", service.Spec.Name, declaredNetwork.Name, err)
			return errors.Join(err, cluster.reconnectServices(ctx, declaredNetwork.Name, formerNetwork.ID, formerNetwork.ID, stoppedServices))
		}
	}

	if err := cluster.removeDockerNetwork(ctx, declaredNetwork.Name, formerNetwork.ID); err != nil {
		reconnectError := cluster.reconnectServices(ctx, declaredNetwork.Name, formerNetwork.ID, formerNetwork.ID, stoppedServices)
		if reconnectError != nil {
			// Swarm removed the network, and only the manager's own copy is still
			// there: no service can be on it.
			return fmt.Errorf("the services of stack %s are stopped, because network %s could not be created again. Run nemo up to start them: %w", cluster.stackName, declaredNetwork.Name, errors.Join(err, reconnectError))
		}
		return err
	}

	networkID, createError := cluster.createDockerNetwork(ctx, declaredNetwork.Name, cluster.buildNetworkOptions(declaredNetwork))
	if createError != nil {
		restoredNetworkID, err := cluster.createDockerNetwork(ctx, declaredNetwork.Name, client.NetworkCreateOptions{
			Driver:     formerNetwork.Driver,
			Scope:      formerNetwork.Scope,
			EnableIPv4: &formerNetwork.EnableIPv4,
			EnableIPv6: &formerNetwork.EnableIPv6,
			IPAM:       &formerNetwork.IPAM,
			Internal:   formerNetwork.Internal,
			Attachable: formerNetwork.Attachable,
			Options:    formerNetwork.Options,
			Labels:     formerNetwork.Labels,
		})
		if err != nil {
			return fmt.Errorf("the services of stack %s are stopped, because network %s could not be created again. Run nemo up to start them: %w", cluster.stackName, declaredNetwork.Name, errors.Join(createError, err))
		}
		return errors.Join(createError, cluster.reconnectServices(ctx, declaredNetwork.Name, formerNetwork.ID, restoredNetworkID, stoppedServices))
	}
	return cluster.reconnectServices(ctx, declaredNetwork.Name, formerNetwork.ID, networkID, stoppedServices)
}
