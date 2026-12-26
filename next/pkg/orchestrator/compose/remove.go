package compose

import (
	"context"
	"fmt"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"

	"github.com/sntns/nemo/next/pkg/docker"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/labels"
)

const (
	// swarmTaskLabel is the label that Swarm puts on the container of a task.
	// This Docker may be a node of a Swarm.
	swarmTaskLabel = "com.docker.swarm.task.id"
	// containerReleaseTimeout is the time that nemo gives Swarm to remove the
	// containers of the tasks that ended.
	containerReleaseTimeout = 15 * time.Second
	containerPollInterval   = 250 * time.Millisecond
)

// RemoveNetwork removes a network of the stack.
func (compose *Orchestrator) RemoveNetwork(ctx context.Context, networkName string) error {
	dockerClient, err := compose.connect()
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
	if foundNetwork.Labels[labels.Stack] != compose.stackName {
		return errdefs.Errorf(errdefs.ErrPrecondition, "network %s does not belong to stack %s", networkName, compose.stackName)
	}
	return compose.removeDockerNetwork(ctx, networkName, foundNetwork.ID)
}

func (compose *Orchestrator) removeDockerNetwork(ctx context.Context, networkName, networkID string) error {
	dockerClient, err := compose.connect()
	if err != nil {
		return err
	}
	_, err = dockerClient.API().NetworkRemove(ctx, networkID, client.NetworkRemoveOptions{})
	if err == nil || docker.IsNotFound(err) {
		return nil
	}
	if docker.IsInUse(err) {
		return errdefs.Errorf(errdefs.ErrConflict, "network %s is in use: %w", networkName, err)
	}
	return fmt.Errorf("removing network %s: %w", networkName, err)
}

// RemoveVolume removes a volume of the stack. If only containers of ended Swarm
// tasks use the volume, it tries again, because Swarm removes them a moment
// later.
func (compose *Orchestrator) RemoveVolume(ctx context.Context, volumeName string) error {
	dockerClient, err := compose.connect()
	if err != nil {
		return err
	}
	foundVolume, err := dockerClient.VolumeFind(ctx, volumeName)
	if err != nil {
		return err
	}
	if foundVolume == nil {
		return nil
	}
	if foundVolume.Labels[labels.Stack] != compose.stackName {
		return errdefs.Errorf(errdefs.ErrPrecondition, "volume %s does not belong to stack %s", volumeName, compose.stackName)
	}

	deadline := time.Now().Add(containerReleaseTimeout)
	for {
		_, err := dockerClient.API().VolumeRemove(ctx, volumeName, client.VolumeRemoveOptions{})
		if err == nil || docker.IsNotFound(err) {
			return nil
		}
		if !docker.IsInUse(err) {
			return fmt.Errorf("removing volume %s: %w", volumeName, err)
		}
		inUseError := errdefs.Errorf(errdefs.ErrConflict, "volume %s is in use: %w", volumeName, err)
		if time.Now().After(deadline) {
			return inUseError
		}
		containers, err := dockerClient.ContainerList(ctx, client.Filters{}.Add("volume", volumeName))
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			// The refusal of Docker says more than the failure of the list.
			return inUseError
		}
		for _, summary := range containers {
			if summary.Labels[swarmTaskLabel] == "" || summary.State == container.StateRunning {
				return inUseError
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(containerPollInterval):
		}
	}
}
