package docker

import (
	"context"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"

	"github.com/sntns/nemo/next/pkg/docker"
	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/event"
)

// Stop stops the container. Docker sends SIGTERM, then SIGKILL.
func (d *Driver) Stop(ctx context.Context, runReference driver.RunReference) (bool, error) {
	dockerClient, err := d.connect()
	if err != nil {
		return false, err
	}
	foundContainer, err := findContainer(ctx, dockerClient, runReference)
	if err != nil {
		if errdefs.IsNotFound(err) {
			return false, nil
		}
		return false, err
	}
	switch foundContainer.State {
	case container.StateCreated, container.StateExited, container.StateDead, container.StateRemoving:
		return false, nil
	}

	_, err = dockerClient.API().ContainerStop(ctx, foundContainer.ID, client.ContainerStopOptions{})
	if err != nil {
		if docker.IsNotFound(err) {
			return true, nil
		}
		d.events.Emit(event.Event{
			Kind:  event.Warning,
			RunID: runReference.RunID,
			Text:  "could not stop the installer: " + err.Error(),
		})
		// The installer may still run, or the answer of Docker was lost. Wait
		// for its end.
		_, err = dockerClient.ContainerWait(ctx, foundContainer.ID)
		return true, err
	}
	return true, nil
}
