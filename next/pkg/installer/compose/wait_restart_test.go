package compose

import (
	"context"
	"io"
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"

	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/installer/compose/convert"
)

// restartingDocker has a container that restarted before gill looks at it, and that exits twice
// more before it is healthy.
type restartingDocker struct {
	client.APIClient
	inspectCount int
}

func (d *restartingDocker) ContainerInspect(_ context.Context, containerID string, _ client.ContainerInspectOptions) (client.ContainerInspectResult, error) {
	restartCounts := []int{3, 3, 4, 4, 5, 5}
	inspectedContainer := container.InspectResponse{
		ID:           containerID,
		RestartCount: restartCounts[min(d.inspectCount, len(restartCounts)-1)],
		State: &container.State{
			Status:  container.StateRunning,
			Running: true,
			Health:  &container.Health{Status: container.Starting},
		},
		Config: &container.Config{Tty: true},
	}
	d.inspectCount++
	if d.inspectCount > len(restartCounts) {
		inspectedContainer.State.Health.Status = container.Healthy
	}
	return client.ContainerInspectResult{Container: inspectedContainer}, nil
}

func (d *restartingDocker) ContainerLogs(context.Context, string, client.ContainerLogsOptions) (client.ContainerLogsResult, error) {
	return io.NopCloser(strings.NewReader("cannot reach the queue\n")), nil
}

// A container that exits again and again looks like one that is only slow: the progress
// says why, once for each restart.
func TestWaitForServiceThatRestarts(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		texts := []string{}
		deployer := newDeployer(&restartingDocker{}, event.SinkFunc(func(e event.Event) {
			texts = append(texts, e.Resource+" "+string(e.Status)+": "+e.Text)
		}))
		serviceSpec := &convert.ServiceSpec{Name: "worker", Condition: convert.Healthy}
		err := deployer.waitForService(t.Context(), serviceSpec, []serviceContainer{{id: newContainerID, hasChanged: true}}, true)
		if err != nil {
			t.Fatal(err)
		}
		expectedTexts := []string{
			"service:worker working: 0/1 healthy",
			"service:worker working: 0/1 healthy, after 4 restarts: cannot reach the queue",
			"service:worker working: 0/1 healthy, after 5 restarts: cannot reach the queue",
			"service:worker done: 1/1 healthy",
		}
		if !slices.Equal(texts, expectedTexts) {
			t.Errorf("expected %q, got %q", expectedTexts, texts)
		}
	})
}
