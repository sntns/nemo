package docker

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/moby/moby/client"

	"github.com/sntns/nemo/next/pkg/docker"
	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/labels"
	"github.com/sntns/nemo/next/pkg/target"
)

// List returns the containers of the runs of a stack, sorted by name.
func (d *Driver) List(ctx context.Context, stackName string, targetIdentity target.Identity) ([]driver.RunObject, error) {
	dockerClient, err := d.connect()
	if err != nil {
		return nil, err
	}
	containers, err := dockerClient.ContainerList(ctx, client.Filters{}.Add("label",
		labels.RunStack+"="+stackName,
		labels.RunTarget+"="+labels.HashValue(targetIdentity.String()),
	))
	if err != nil {
		return nil, err
	}

	var runObjects []driver.RunObject
	for _, listedContainer := range containers {
		createdAt := time.Unix(listedContainer.Created, 0)
		containerName := listedContainer.ID
		if len(listedContainer.Names) > 0 {
			containerName = strings.TrimPrefix(listedContainer.Names[0], "/")
		}
		runObject := driver.RunObject{
			RunReference: driver.RunReference{
				Stack:        stackName,
				Installation: listedContainer.Labels[labels.Installation],
				RunID:        listedContainer.Labels[labels.Run],
				Target:       targetIdentity,
			},
			Action:        listedContainer.Labels[labels.RunAction],
			Modifies:      listedContainer.Labels[labels.RunModifies] == "true",
			PreviousRunID: listedContainer.Labels[labels.RunPrevious],
			State:         convertState(listedContainer.State, createdAt),
			Name:          containerName,
			StopCommand:   d.formatStopCommand(containerName),
			CreatedAt:     createdAt,
		}

		if runObject.State == driver.StateExited {
			// Only ContainerInspect returns the end time. A container that was
			// never started is exited here too, but Docker may be starting it:
			// ContainerInspect waits for the end of the start.
			inspectedContainer, err := dockerClient.ContainerInspect(ctx, listedContainer.ID)
			if err != nil {
				if docker.IsNotFound(err) {
					continue
				}
				return nil, err
			}
			runObject.State = convertState(inspectedContainer.State.Status, createdAt)
			runObject.EndedAt, err = time.Parse(time.RFC3339Nano, inspectedContainer.State.FinishedAt)
			if err != nil {
				return nil, fmt.Errorf("container %s: invalid end time: %w", runObject.Name, err)
			}
		}
		runObjects = append(runObjects, runObject)
	}

	slices.SortFunc(runObjects, func(a, b driver.RunObject) int {
		return strings.Compare(a.Name, b.Name)
	})
	return runObjects, nil
}

// formatStopCommand returns the command that the user can type to stop a
// container.
func (d *Driver) formatStopCommand(containerName string) string {
	if d.endpoint.Host != "" {
		return "docker --host " + d.endpoint.Host + " stop " + containerName
	}
	if d.endpoint.Context != "" {
		return "docker --context " + d.endpoint.Context + " stop " + containerName
	}
	return "docker stop " + containerName
}
