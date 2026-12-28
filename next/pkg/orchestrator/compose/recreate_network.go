package compose

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"slices"

	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"

	"github.com/sntns/nemo/next/pkg/docker"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/labels"
	"github.com/sntns/nemo/next/pkg/target"
)

// disconnectedContainer is a container that was taken off a network, with the
// settings that it had asked for on that network.
type disconnectedContainer struct {
	id       string
	settings *network.EndpointSettings
}

// RecreateNetwork takes the containers of the stack off the network, creates the
// network again and puts them back. The containers keep running, and Docker
// publishes their ports again. If a step fails, it puts the former network and
// its containers back.
func (compose *Orchestrator) RecreateNetwork(ctx context.Context, declaredNetwork target.Network) error {
	dockerClient, err := compose.connect()
	if err != nil {
		return err
	}
	formerNetwork, err := dockerClient.NetworkFind(ctx, declaredNetwork.Name)
	if err != nil {
		return err
	}
	if formerNetwork == nil {
		return compose.CreateNetwork(ctx, declaredNetwork)
	}
	if formerNetwork.Labels[labels.Stack] != compose.stackName {
		return errdefs.Errorf(errdefs.ErrPrecondition, "network %s does not belong to stack %s", declaredNetwork.Name, compose.stackName)
	}

	// This lists the stopped containers too: they would not start on the new
	// network.
	containers, err := dockerClient.ContainerList(ctx, client.Filters{}.Add("network", declaredNetwork.Name))
	if err != nil {
		return err
	}
	for _, summary := range containers {
		if summary.Labels[labels.Stack] == compose.stackName {
			continue
		}
		serviceName := summary.Labels[labels.Service]
		if serviceName == "" {
			serviceName = getContainerName(summary)
		}
		return errdefs.Errorf(errdefs.ErrConflict, "network %s is used by %s, which does not belong to stack %s", declaredNetwork.Name, serviceName, compose.stackName)
	}

	var disconnectedContainers []disconnectedContainer
	for _, summary := range containers {
		inspectedContainer, err := dockerClient.ContainerInspect(ctx, summary.ID)
		if docker.IsNotFound(err) {
			continue // it was removed meanwhile
		}
		if err != nil {
			err = fmt.Errorf("disconnecting %s from network %s: %w", getContainerName(summary), declaredNetwork.Name, err)
			return errors.Join(err, compose.reconnectContainers(ctx, declaredNetwork.Name, formerNetwork.ID, disconnectedContainers))
		}
		_, err = dockerClient.API().NetworkDisconnect(ctx, declaredNetwork.Name, client.NetworkDisconnectOptions{Container: summary.ID})
		if docker.IsNotFound(err) {
			continue // it was removed meanwhile
		}
		if err != nil {
			err = fmt.Errorf("disconnecting %s from network %s: %w", getContainerName(summary), declaredNetwork.Name, err)
			return errors.Join(err, compose.reconnectContainers(ctx, declaredNetwork.Name, formerNetwork.ID, disconnectedContainers))
		}
		// Keep what the container asked for, such as its aliases, and not what
		// Docker gave it, such as its address.
		disconnected := disconnectedContainer{id: summary.ID}
		formerSettings := inspectedContainer.NetworkSettings.Networks[declaredNetwork.Name]
		if formerSettings != nil {
			disconnected.settings = &network.EndpointSettings{
				IPAMConfig: formerSettings.IPAMConfig,
				Links:      formerSettings.Links,
				Aliases:    formerSettings.Aliases,
				DriverOpts: formerSettings.DriverOpts,
				GwPriority: formerSettings.GwPriority,
				MacAddress: formerSettings.MacAddress,
			}
		}
		disconnectedContainers = append(disconnectedContainers, disconnected)
	}

	if err := compose.removeDockerNetwork(ctx, declaredNetwork.Name, formerNetwork.ID); err != nil {
		return errors.Join(err, compose.reconnectContainers(ctx, declaredNetwork.Name, formerNetwork.ID, disconnectedContainers))
	}

	networkID, createError := compose.createDockerNetwork(ctx, declaredNetwork.Name, compose.buildNetworkOptions(declaredNetwork))
	if createError != nil {
		restoredNetworkID, err := compose.createDockerNetwork(ctx, declaredNetwork.Name, client.NetworkCreateOptions{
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
			return fmt.Errorf("the services of stack %s run without network %s. Run nemo up to reconnect them: %w", compose.stackName, declaredNetwork.Name, errors.Join(createError, err))
		}
		return errors.Join(createError, compose.reconnectContainers(ctx, declaredNetwork.Name, restoredNetworkID, disconnectedContainers))
	}
	disconnectedContainers = slices.DeleteFunc(disconnectedContainers, func(disconnected disconnectedContainer) bool {
		return !hasAddressInNetwork(disconnected, declaredNetwork.IPAM)
	})
	return compose.reconnectContainers(ctx, declaredNetwork.Name, networkID, disconnectedContainers)
}

// hasAddressInNetwork returns false for a container that asked for an address that is in
// no subnet of the network. Docker refuses to connect it. The upgrade that follows
// creates it again, with the address that its bundle gives it now.
func hasAddressInNetwork(disconnected disconnectedContainer, ipam target.IPAM) bool {
	if disconnected.settings == nil || disconnected.settings.IPAMConfig == nil {
		return true
	}
	for _, address := range []netip.Addr{disconnected.settings.IPAMConfig.IPv4Address, disconnected.settings.IPAMConfig.IPv6Address} {
		isInSubnet := slices.ContainsFunc(ipam.Pools, func(pool target.IPAMPool) bool {
			return pool.Subnet.Contains(address)
		})
		if address.IsValid() && !isInSubnet {
			return false
		}
	}
	return true
}

// reconnectContainers puts containers back on a network. currentNetworkID is the ID of
// the new network, or of the former one if it is still there.
func (compose *Orchestrator) reconnectContainers(ctx context.Context, networkName, currentNetworkID string, disconnectedContainers []disconnectedContainer) error {
	dockerClient, err := compose.connect()
	if err != nil {
		return err
	}
	var connectErrors []error
	for _, disconnected := range disconnectedContainers {
		_, err := dockerClient.API().NetworkConnect(ctx, currentNetworkID, client.NetworkConnectOptions{
			Container:      disconnected.id,
			EndpointConfig: disconnected.settings,
		})
		if docker.IsNotFound(err) {
			continue // it was removed meanwhile
		}
		if err != nil {
			connectErrors = append(connectErrors, fmt.Errorf("reconnecting container %s to network %s: %w", disconnected.id[:12], networkName, err))
		}
	}
	return errors.Join(connectErrors...)
}
