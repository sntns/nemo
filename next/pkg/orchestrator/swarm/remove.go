package swarm

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/moby/moby/client"

	"github.com/sntns/nemo/next/pkg/contract"
	"github.com/sntns/nemo/next/pkg/docker"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/labels"
)

// networkRemovalTimeout is the time that the manager may take to remove its own copy
// of a network, once Swarm has removed the network.
const networkRemovalTimeout = 30 * time.Second

// RemoveNetwork removes a network of the stack. It first waits for the tasks that
// are stopping on the network, because a node keeps the network, and its name,
// until they have ended.
func (cluster *Orchestrator) RemoveNetwork(ctx context.Context, networkName string) error {
	dockerClient, err := cluster.connect()
	if err != nil {
		return err
	}
	foundNetwork, err := dockerClient.NetworkFind(ctx, networkName)
	if err != nil {
		return err
	}
	if foundNetwork == nil {
		return nil
	}
	if foundNetwork.Labels[labels.Stack] != cluster.stackName {
		return errdefs.Errorf(errdefs.ErrPrecondition, "network %s does not belong to stack %s", networkName, cluster.stackName)
	}
	allServices, err := cluster.listSwarmServices(ctx, client.Filters{})
	if err != nil {
		return err
	}
	if err := cluster.waitForStoppingTasksOnNetwork(ctx, allServices, networkName, foundNetwork.ID); err != nil {
		return fmt.Errorf("network %s: %w", networkName, err)
	}
	return cluster.removeDockerNetwork(ctx, networkName, foundNetwork.ID)
}

// removeDockerNetwork removes a network and waits until the manager does not have it
// any more. The manager keeps its own copy of the network while a container that
// Swarm has forgotten is on it, and no network of the same name can be created then.
// removeDockerNetwork returns an error if the manager still has the network after
// networkRemovalTimeout.
func (cluster *Orchestrator) removeDockerNetwork(ctx context.Context, networkName, networkID string) error {
	dockerClient, err := cluster.connect()
	if err != nil {
		return err
	}
	_, err = dockerClient.API().NetworkRemove(ctx, networkID, client.NetworkRemoveOptions{})
	if err != nil && !docker.IsNotFound(err) {
		if docker.IsInUse(err) {
			return errdefs.Errorf(errdefs.ErrConflict, "network %s is in use: %w", networkName, err)
		}
		return fmt.Errorf("removing network %s: %w", networkName, err)
	}

	deadline := time.Now().Add(networkRemovalTimeout)
	for time.Now().Before(deadline) {
		foundNetwork, err := dockerClient.NetworkFind(ctx, networkName)
		if err != nil {
			return err
		}
		if foundNetwork == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(pollInterval):
		}
	}
	return fmt.Errorf("network %s was removed from the Swarm, but the manager still has it after %s: a container may still be on it. Run docker network inspect %s on the manager to see its containers", networkName, networkRemovalTimeout, networkName)
}

// RemoveVolume removes a volume of the stack from every node. The error is
// errdefs.ErrConflict only if every failure is a volume in use. RemoveVolume returns
// an error if a node is down, because the node still has its volumes when it comes
// back. It says nothing of a drained node, which it does not reach either: only
// ListVolumes warns about it.
func (cluster *Orchestrator) RemoveVolume(ctx context.Context, volumeName string) error {
	allServices, err := cluster.listSwarmServices(ctx, client.Filters{})
	if err != nil {
		return fmt.Errorf("removing volume %s: %w", volumeName, err)
	}
	// A task that is stopping still uses its volumes.
	planNodeID := "volume:" + volumeName
	if err := cluster.waitForStoppingTasksOfStack(ctx, allServices, planNodeID); err != nil {
		return fmt.Errorf("removing volume %s: %w", volumeName, err)
	}
	responses, unavailableNodes, err := cluster.runNodeCommand(ctx, planNodeID, []string{contract.NodeRemoveVolumeCommand, cluster.stackName, volumeName})
	if err != nil {
		return fmt.Errorf("removing volume %s: %w", volumeName, err)
	}

	var removeErrors []error
	isOnlyInUse := true
	for _, response := range responses {
		switch response.ErrorCode {
		case "": // removed, or not there
		case contract.NodeErrorInUse:
			removeErrors = append(removeErrors, fmt.Errorf("node %s: %s", response.hostname, response.Error))
		case contract.NodeErrorNotOwned:
			removeErrors = append(removeErrors, errdefs.Errorf(errdefs.ErrPrecondition, "node %s: %s", response.hostname, response.Error))
			isOnlyInUse = false
		default:
			removeErrors = append(removeErrors, fmt.Errorf("node %s: %s", response.hostname, response.Error))
			isOnlyInUse = false
		}
	}
	for _, unavailable := range unavailableNodes {
		if unavailable.isDown {
			removeErrors = append(removeErrors, fmt.Errorf("node %s is down and may still have volume %s: try again when the node is back", unavailable.hostname, volumeName))
			isOnlyInUse = false
		}
	}
	if len(removeErrors) > 0 && isOnlyInUse {
		return errdefs.Errorf(errdefs.ErrConflict, "%w", errors.Join(removeErrors...))
	}
	return errors.Join(removeErrors...)
}
