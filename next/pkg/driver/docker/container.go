package docker

import (
	"context"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"

	"github.com/sntns/nemo/next/pkg/docker"
	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/labels"
)

// startTimeout is the time that a nemo may take between the creation and the start
// of a container.
const startTimeout = time.Minute

// findContainer finds the container of a run by its labels.
func findContainer(ctx context.Context, dockerClient *docker.Client, runReference driver.RunReference) (container.Summary, error) {
	containers, err := dockerClient.ContainerList(ctx, client.Filters{}.Add("label",
		labels.RunStack+"="+runReference.Stack,
		labels.RunTarget+"="+labels.HashValue(runReference.Target.String()),
		labels.Installation+"="+runReference.Installation,
		labels.Run+"="+runReference.RunID,
	))
	if err != nil {
		return container.Summary{}, err
	}
	if len(containers) == 0 {
		return container.Summary{}, errdefs.Errorf(errdefs.ErrNotFound, "no container found for run %s of %s", runReference.RunID, runReference.Installation)
	}

	foundContainer := containers[0]
	if foundContainer.State == container.StateCreated {
		// Docker may be starting the container. ContainerInspect waits for the
		// end of the start, and ContainerList does not.
		inspectedContainer, err := dockerClient.ContainerInspect(ctx, foundContainer.ID)
		if err != nil {
			return container.Summary{}, err
		}
		foundContainer.State = inspectedContainer.State.Status
	}
	return foundContainer, nil
}

// convertState returns the state of the run object of a container.
func convertState(containerState container.ContainerState, createdAt time.Time) driver.State {
	switch containerState {
	case container.StateExited, container.StateDead, container.StateRemoving:
		return driver.StateExited
	case container.StateCreated:
		// Start copies the files into the container before it starts it. If the
		// container is still not started later, its nemo was killed, and nothing
		// will start it.
		if time.Since(createdAt) < startTimeout {
			return driver.StateRunning
		}
		return driver.StateExited
	default:
		return driver.StateRunning
	}
}
