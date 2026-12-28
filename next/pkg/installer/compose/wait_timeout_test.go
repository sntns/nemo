package compose

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"

	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/installer/compose/convert"
)

// busyDocker answers once about a container that keeps restarting. Then it does not
// answer before the context ends.
type busyDocker struct {
	client.APIClient
	inspectCount int
}

func (d *busyDocker) ContainerInspect(ctx context.Context, containerID string, _ client.ContainerInspectOptions) (client.ContainerInspectResult, error) {
	d.inspectCount++
	if d.inspectCount > 1 {
		<-ctx.Done()
		return client.ContainerInspectResult{}, ctx.Err()
	}
	return client.ContainerInspectResult{Container: container.InspectResponse{
		ID:           containerID,
		RestartCount: 3,
		State: &container.State{
			Status:     container.StateRestarting,
			Running:    true,
			Restarting: true,
		},
		Config: &container.Config{Tty: true},
	}}, nil
}

func (d *busyDocker) ContainerLogs(context.Context, string, client.ContainerLogsOptions) (client.ContainerLogsResult, error) {
	return io.NopCloser(strings.NewReader("no database\n")), nil
}

// The time may run out while Docker answers. The error still says why the container
// restarts, and not that a request failed.
func TestWaitForContainerTimeoutDuringInspect(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		deployer := newDeployer(&busyDocker{}, event.Discard)
		timedOut := errors.New("timed out (timeout 12s)")
		ctx, cancel := context.WithTimeoutCause(t.Context(), 12*time.Second, timedOut)
		defer cancel()

		err := deployer.waitForContainer(ctx, serviceContainer{id: newContainerID}, convert.Running, func(error) {})
		if !errors.Is(err, timedOut) {
			t.Fatalf("expected the timeout, got %v", err)
		}
		for _, expectedText := range []string{"after 3 restarts", "no database"} {
			if !strings.Contains(err.Error(), expectedText) {
				t.Errorf("expected %q in the error, got %v", expectedText, err)
			}
		}
	})
}
