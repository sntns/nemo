// Package node implements the command gill node. nemo only reaches the managers
// of a Swarm, so it runs this command on each node to list and remove the
// volumes and the images of that node.
package node

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"

	"github.com/sntns/nemo/next/pkg/contract"
	"github.com/sntns/nemo/next/pkg/docker"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/labels"
	"github.com/sntns/nemo/next/pkg/orchestrator/dockerimage"
)

const (
	// swarmTaskLabel is the label that Swarm puts on the container of a task.
	swarmTaskLabel = "com.docker.swarm.task.id"
	// containerReleaseTimeout is the time that gill gives Swarm to remove the
	// containers of the tasks that ended.
	containerReleaseTimeout = 15 * time.Second
	containerPollInterval   = 250 * time.Millisecond
)

// RunNodeCommand runs a command on the Docker Engine of this node, and prints its
// response as a line of JSON. A command that fails is in the response.
// RunNodeCommand returns an error only if it cannot print a response.
func RunNodeCommand(ctx context.Context, arguments []string, output io.Writer) error {
	if len(arguments) < 2 {
		return errdefs.Errorf(errdefs.ErrInvalid, "invalid arguments %q: expected gill node COMMAND STACK [NAME]", arguments)
	}
	dockerAPI, err := client.New(client.FromEnv)
	if err != nil {
		return fmt.Errorf("cannot connect to the Docker of the node: %w", err)
	}
	dockerClient := docker.New(dockerAPI)
	response := AnswerNodeCommand(ctx, dockerClient, arguments)
	response.NodeID = os.Getenv(contract.NodeIDEnv)
	return errors.Join(json.NewEncoder(output).Encode(response), dockerClient.Close())
}

// AnswerNodeCommand runs a command of gill node on a Docker Engine. The arguments are
// the command, the stack and, to remove something, its name.
func AnswerNodeCommand(ctx context.Context, dockerClient *docker.Client, arguments []string) contract.NodeResponse {
	response := contract.NodeResponse{}
	command := arguments[0]
	stackName := arguments[1]

	var err error
	switch command {
	case contract.NodeListVolumesCommand:
		response.Volumes, err = listVolumes(ctx, dockerClient, stackName)
	case contract.NodeRemoveVolumeCommand:
		if len(arguments) != 3 {
			err = errdefs.Errorf(errdefs.ErrInvalid, "invalid arguments %q: expected gill node remove-volume STACK VOLUME", arguments)
			break
		}
		err = removeVolume(ctx, dockerClient, stackName, arguments[2])
	case contract.NodeRemoveImageCommand:
		if len(arguments) != 3 {
			err = errdefs.Errorf(errdefs.ErrInvalid, "invalid arguments %q: expected gill node remove-image STACK IMAGE", arguments)
			break
		}
		err = dockerimage.NewStore(dockerClient).RemoveImage(ctx, arguments[2])
	default:
		err = errdefs.Errorf(errdefs.ErrNotImplemented, "unknown command of gill node: %q", arguments)
	}
	if err == nil {
		return response
	}

	response.Error = err.Error()
	switch {
	case errdefs.IsConflict(err):
		response.ErrorCode = contract.NodeErrorInUse
	case errors.Is(err, errdefs.ErrPrecondition):
		response.ErrorCode = contract.NodeErrorNotOwned
	default:
		response.ErrorCode = contract.NodeErrorFailed
	}
	return response
}

// listVolumes returns the volumes of a stack on this Docker Engine. The value for a
// volume is the installation whose installer created it, or an empty string.
func listVolumes(ctx context.Context, dockerClient *docker.Client, stackName string) (map[string]string, error) {
	stackLabel := client.Filters{}.Add("label", labels.Stack+"="+stackName)
	foundVolumes, err := dockerClient.API().VolumeList(ctx, client.VolumeListOptions{Filters: stackLabel})
	if err != nil {
		return nil, fmt.Errorf("listing volumes: %w", err)
	}
	volumes := map[string]string{}
	for _, volume := range foundVolumes.Items {
		volumes[volume.Name] = volume.Labels[labels.Installation]
	}
	return volumes, nil
}

// removeVolume removes a volume of a stack from this Docker Engine. If only containers
// of ended Swarm tasks use the volume, it tries again, because Swarm removes
// them a moment later.
func removeVolume(ctx context.Context, dockerClient *docker.Client, stackName, volumeName string) error {
	foundVolume, err := dockerClient.VolumeFind(ctx, volumeName)
	if err != nil {
		return err
	}
	if foundVolume == nil {
		return nil
	}
	if foundVolume.Labels[labels.Stack] != stackName {
		return errdefs.Errorf(errdefs.ErrPrecondition, "volume %s does not belong to stack %s", volumeName, stackName)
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
