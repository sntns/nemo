package compose

import (
	"context"
	"errors"
	"testing"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/volume"
	"github.com/moby/moby/client"

	"github.com/sntns/nemo/next/pkg/docker"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/labels"
)

// interruptedDocker is a Docker where only the container of an ended Swarm task has
// the volume shop_data. The person interrupts nemo while it waits for Swarm to remove
// this container.
type interruptedDocker struct {
	client.APIClient
	interrupt context.CancelFunc
	// listError is what the list of the containers returns.
	listError error
}

func (d interruptedDocker) VolumeInspect(context.Context, string, client.VolumeInspectOptions) (client.VolumeInspectResult, error) {
	return client.VolumeInspectResult{Volume: volume.Volume{
		Name:   "shop_data",
		Labels: map[string]string{labels.Stack: "shop"},
	}}, nil
}

func (d interruptedDocker) VolumeRemove(context.Context, string, client.VolumeRemoveOptions) (client.VolumeRemoveResult, error) {
	return client.VolumeRemoveResult{}, errdefs.Errorf(errdefs.ErrConflict, "volume is in use - [c1]")
}

func (d interruptedDocker) ContainerList(context.Context, client.ContainerListOptions) (client.ContainerListResult, error) {
	d.interrupt()
	endedTask := container.Summary{
		ID:     "c1",
		State:  container.StateExited,
		Labels: map[string]string{swarmTaskLabel: "t1"},
	}
	return client.ContainerListResult{Items: []container.Summary{endedTask}}, d.listError
}

func TestRemoveVolumeInterrupted(t *testing.T) {
	for name, listError := range map[string]error{
		"while it waits": nil,
		"while it lists": context.Canceled,
	} {
		t.Run(name, func(t *testing.T) {
			ctx, interrupt := context.WithCancel(t.Context())
			defer interrupt()
			dockerAPI := interruptedDocker{interrupt: interrupt, listError: listError}
			compose := &Orchestrator{stackName: "shop", dockerClient: docker.New(dockerAPI)}

			err := compose.RemoveVolume(ctx, "shop_data")

			if !errors.Is(err, context.Canceled) || errdefs.IsConflict(err) {
				t.Errorf("expected context.Canceled and no conflict, got %v", err)
			}
		})
	}
}

// Docker refuses to remove the volume, then fails to list its containers.
func TestRemoveVolumeListError(t *testing.T) {
	dockerAPI := interruptedDocker{interrupt: func() {}, listError: errors.New("connection lost")}
	compose := &Orchestrator{stackName: "shop", dockerClient: docker.New(dockerAPI)}
	err := compose.RemoveVolume(t.Context(), "shop_data")
	if !errdefs.IsConflict(err) {
		t.Errorf("expected errdefs.ErrConflict, got %v", err)
	}
}
