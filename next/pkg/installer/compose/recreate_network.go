package compose

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"

	"github.com/sntns/nemo/next/pkg/docker"
	"github.com/sntns/nemo/next/pkg/installer"
	"github.com/sntns/nemo/next/pkg/labels"
)

// hasDeclarationChanged reports whether a network was created from another
// declaration than that of the bundle. It is false for a network that has no hash,
// because an earlier gill created it, and for a network of nemo, whose hash is another
// one: they stay as they are.
func hasDeclarationChanged(existingNetwork network.Summary, networkSpec docker.NetworkSpec) bool {
	isCreatedByGill := existingNetwork.Labels[labels.Installation] != ""
	existingHash := existingNetwork.Labels[labels.Hash]
	return isCreatedByGill && existingHash != "" && existingHash != networkSpec.Options.Labels[labels.Hash]
}

// disconnectedContainer is a container that was taken off a network, with the
// settings that it had asked for on that network.
type disconnectedContainer struct {
	id       string
	settings *network.EndpointSettings
	// isOwn is true if the container belongs to this installation, and not to
	// another one of the stack.
	isOwn bool
}

// recreateNetwork takes the containers off a network, creates the network again and
// puts back those of the other installations of the stack. Those of this installation
// stay off the network: convergeService sees it and replaces them. If a step fails,
// recreateNetwork puts the former network and all its containers back.
func (d *Deployer) recreateNetwork(ctx context.Context, project *installer.Project, formerNetwork network.Summary, networkSpec docker.NetworkSpec) error {
	// If gill is stopped now, it must not leave the containers without a network.
	ctx = context.WithoutCancel(ctx)

	// This lists the stopped containers too: they would not start on the new
	// network.
	containers, err := d.dockerClient.ContainerList(ctx, client.Filters{}.Add("network", networkSpec.Name))
	if err != nil {
		return err
	}
	var disconnectedContainers []disconnectedContainer
	for _, containerSummary := range containers {
		inspectedContainer, err := d.dockerClient.ContainerInspect(ctx, containerSummary.ID)
		if docker.IsNotFound(err) {
			continue // it was removed meanwhile
		}
		if err != nil {
			return errors.Join(err, d.reconnectContainers(ctx, networkSpec.Name, formerNetwork.ID, disconnectedContainers))
		}
		_, err = d.dockerClient.API().NetworkDisconnect(ctx, networkSpec.Name, client.NetworkDisconnectOptions{Container: containerSummary.ID})
		if docker.IsNotFound(err) {
			continue // it was removed meanwhile
		}
		if err != nil {
			err = fmt.Errorf("disconnecting container %s from network %s: %w", containerSummary.ID[:12], networkSpec.Name, err)
			return errors.Join(err, d.reconnectContainers(ctx, networkSpec.Name, formerNetwork.ID, disconnectedContainers))
		}
		// Keep what the container asked for, such as its aliases, and not what
		// Docker gave it, such as its address.
		disconnected := disconnectedContainer{
			id:    containerSummary.ID,
			isOwn: containerSummary.Labels[labels.Installation] == project.Name,
		}
		formerSettings := inspectedContainer.NetworkSettings.Networks[networkSpec.Name]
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

	if err := d.dockerClient.NetworkRemove(ctx, &formerNetwork); err != nil {
		return errors.Join(err, d.reconnectContainers(ctx, networkSpec.Name, formerNetwork.ID, disconnectedContainers))
	}

	createdNetwork, createError := d.dockerClient.API().NetworkCreate(ctx, networkSpec.Name, networkSpec.Options)
	if createError != nil {
		createError = fmt.Errorf("creating network %s: %w", networkSpec.Name, createError)
		restoredNetwork, err := d.dockerClient.API().NetworkCreate(ctx, networkSpec.Name, client.NetworkCreateOptions{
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
			return errors.Join(createError, fmt.Errorf("creating the former network %s again: %w", networkSpec.Name, err))
		}
		return errors.Join(createError, d.reconnectContainers(ctx, networkSpec.Name, restoredNetwork.ID, disconnectedContainers))
	}
	otherContainers := slices.DeleteFunc(disconnectedContainers, func(disconnected disconnectedContainer) bool {
		return disconnected.isOwn
	})
	return d.reconnectContainers(ctx, networkSpec.Name, createdNetwork.ID, otherContainers)
}

// reconnectContainers puts containers back on a network. networkID is that of the
// new network, or of the former one if it is still there.
func (d *Deployer) reconnectContainers(ctx context.Context, networkName, networkID string, disconnectedContainers []disconnectedContainer) error {
	var connectErrors []error
	for _, disconnected := range disconnectedContainers {
		_, err := d.dockerClient.API().NetworkConnect(ctx, networkID, client.NetworkConnectOptions{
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
