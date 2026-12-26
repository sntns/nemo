package swarm

import (
	"context"
	"errors"
	"fmt"

	"github.com/moby/moby/client"

	"github.com/sntns/nemo/next/pkg/contract"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/target"
)

// GetMachine describes the machine of the manager, and counts the other nodes. It
// counts a node that is down too, because it takes tasks again once it is back.
func (cluster *Orchestrator) GetMachine(ctx context.Context) (target.Machine, error) {
	imageStore, err := cluster.connectImageStore()
	if err != nil {
		return target.Machine{}, err
	}
	platform, err := imageStore.GetPlatform(ctx)
	if err != nil {
		return target.Machine{}, err
	}
	swarmNodes, err := cluster.listSwarmNodes(ctx)
	if err != nil {
		return target.Machine{}, err
	}
	return target.Machine{
		Platform:          platform,
		OtherMachineCount: len(swarmNodes) - 1,
	}, nil
}

// FindImages returns the images that the manager has among imageNames, each with the
// name by which the manager's Docker runs it.
func (cluster *Orchestrator) FindImages(ctx context.Context, imageNames []string) (map[string]string, error) {
	imageStore, err := cluster.connectImageStore()
	if err != nil {
		return nil, err
	}
	return imageStore.FindImages(ctx, imageNames)
}

// LoadImage loads an image into the manager's Docker.
func (cluster *Orchestrator) LoadImage(ctx context.Context, image target.Image, reportSentBytes func(sentBytes int64)) error {
	imageStore, err := cluster.connectImageStore()
	if err != nil {
		return err
	}
	return imageStore.LoadImage(ctx, image, reportSentBytes)
}

// RemoveImage removes an image from every node. The error is errdefs.ErrConflict
// only if every failure is an image in use. RemoveImage returns an error if a node is
// down, because the node still has its images when it comes back. It says nothing of
// a drained node, which it does not reach either.
func (cluster *Orchestrator) RemoveImage(ctx context.Context, imageName string) error {
	allServices, err := cluster.listSwarmServices(ctx, client.Filters{})
	if err != nil {
		return fmt.Errorf("removing image %s: %w", imageName, err)
	}
	// A task that is stopping still uses its image.
	planNodeID := "image:" + imageName
	if err := cluster.waitForStoppingTasksOfStack(ctx, allServices, planNodeID); err != nil {
		return fmt.Errorf("removing image %s: %w", imageName, err)
	}
	responses, unavailableNodes, err := cluster.runNodeCommand(ctx, planNodeID, []string{contract.NodeRemoveImageCommand, cluster.stackName, imageName})
	if err != nil {
		return fmt.Errorf("removing image %s: %w", imageName, err)
	}

	var removeErrors []error
	isOnlyInUse := true
	for _, response := range responses {
		switch response.ErrorCode {
		case "": // removed, or not there
		case contract.NodeErrorInUse:
			removeErrors = append(removeErrors, fmt.Errorf("node %s: %s", response.hostname, response.Error))
		default:
			removeErrors = append(removeErrors, fmt.Errorf("node %s: %s", response.hostname, response.Error))
			isOnlyInUse = false
		}
	}
	for _, unavailable := range unavailableNodes {
		if unavailable.isDown {
			removeErrors = append(removeErrors, fmt.Errorf("node %s is down and may still have image %s: try again when the node is back", unavailable.hostname, imageName))
			isOnlyInUse = false
		}
	}
	if len(removeErrors) > 0 && isOnlyInUse {
		return errdefs.Errorf(errdefs.ErrConflict, "%w", errors.Join(removeErrors...))
	}
	return errors.Join(removeErrors...)
}
