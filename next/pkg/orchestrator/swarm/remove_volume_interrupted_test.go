package swarm

import (
	"context"
	"errors"
	"testing"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/swarm"
	"github.com/moby/moby/api/types/system"
	"github.com/moby/moby/api/types/volume"
	"github.com/moby/moby/client"

	"github.com/sntns/nemo/next/pkg/docker"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/labels"
)

// interruptedDocker is the Docker of the only node of a Swarm, where the container of
// an ended task still has the volume shop_data. The person interrupts nemo while it
// waits for Swarm to remove this container.
type interruptedDocker struct {
	client.APIClient
	interrupt context.CancelFunc
}

func (d interruptedDocker) Info(context.Context, client.InfoOptions) (client.SystemInfoResult, error) {
	return client.SystemInfoResult{Info: system.Info{Name: "vm1", Swarm: swarm.Info{NodeID: "n1"}}}, nil
}

func (d interruptedDocker) NodeList(context.Context, client.NodeListOptions) (client.NodeListResult, error) {
	manager := swarm.Node{
		ID:   "n1",
		Spec: swarm.NodeSpec{Availability: swarm.NodeAvailabilityActive},
	}
	return client.NodeListResult{Items: []swarm.Node{manager}}, nil
}

func (d interruptedDocker) ServiceList(context.Context, client.ServiceListOptions) (client.ServiceListResult, error) {
	return client.ServiceListResult{}, nil
}

func (d interruptedDocker) TaskList(context.Context, client.TaskListOptions) (client.TaskListResult, error) {
	return client.TaskListResult{}, nil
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
		Labels: map[string]string{"com.docker.swarm.task.id": "t1"},
	}
	return client.ContainerListResult{Items: []container.Summary{endedTask}}, nil
}

func TestRemoveVolumeInterrupted(t *testing.T) {
	ctx, interrupt := context.WithCancel(t.Context())
	defer interrupt()
	cluster := &Orchestrator{
		stackName:    "shop",
		dockerClient: docker.New(interruptedDocker{interrupt: interrupt}),
		events:       event.Discard,
	}

	err := cluster.RemoveVolume(ctx, "shop_data")

	if !errors.Is(err, context.Canceled) || errdefs.IsConflict(err) {
		t.Errorf("expected context.Canceled and no conflict, got %v", err)
	}
}
