package docker

import (
	"context"
	"fmt"
	"io"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
)

// shortIDLength is how many characters of the ID of a container an error shows,
// as docker ps does.
const shortIDLength = 12

// ContainerCreate creates a container and returns its ID.
func (c *Client) ContainerCreate(ctx context.Context, options client.ContainerCreateOptions) (string, error) {
	createdContainer, err := c.api.ContainerCreate(ctx, options)
	if err != nil {
		return "", fmt.Errorf("creating container %s: %w", options.Name, err)
	}
	return createdContainer.ID, nil
}

// ContainerList returns the containers that the filters select, those that are
// stopped included.
func (c *Client) ContainerList(ctx context.Context, filters client.Filters) ([]container.Summary, error) {
	listResult, err := c.api.ContainerList(ctx, client.ContainerListOptions{
		All:     true,
		Filters: filters,
	})
	if err != nil {
		return nil, fmt.Errorf("listing containers: %w", err)
	}
	return listResult.Items, nil
}

// ContainerInspect describes a container.
func (c *Client) ContainerInspect(ctx context.Context, containerID string) (container.InspectResponse, error) {
	inspectResult, err := c.api.ContainerInspect(ctx, containerID, client.ContainerInspectOptions{})
	if err != nil {
		return container.InspectResponse{}, fmt.Errorf("inspecting container %s: %w", containerID[:shortIDLength], err)
	}
	return inspectResult.Container, nil
}

// ContainerStart starts a container.
func (c *Client) ContainerStart(ctx context.Context, containerID string) error {
	if _, err := c.api.ContainerStart(ctx, containerID, client.ContainerStartOptions{}); err != nil {
		return fmt.Errorf("starting container %s: %w", containerID[:shortIDLength], err)
	}
	return nil
}

// ContainerWait waits until a container stops, and returns its exit code.
func (c *Client) ContainerWait(ctx context.Context, containerID string) (int64, error) {
	waitResult := c.api.ContainerWait(ctx, containerID, client.ContainerWaitOptions{
		Condition: container.WaitConditionNotRunning,
	})
	select {
	case response := <-waitResult.Result:
		if response.Error != nil {
			return response.StatusCode, fmt.Errorf("waiting for container %s: %s", containerID[:shortIDLength], response.Error.Message)
		}
		return response.StatusCode, nil
	case err := <-waitResult.Error:
		return 0, fmt.Errorf("waiting for container %s: %w", containerID[:shortIDLength], err)
	}
}

// ContainerCopy extracts a tar archive in a directory of a container. The files
// have the owners that the archive gives them.
func (c *Client) ContainerCopy(ctx context.Context, containerID, directory string, archive io.Reader) error {
	_, err := c.api.CopyToContainer(ctx, containerID, client.CopyToContainerOptions{
		DestinationPath: directory,
		Content:         archive,
	})
	if err != nil {
		return fmt.Errorf("copying into container %s: %w", containerID[:shortIDLength], err)
	}
	return nil
}

// ContainerCopyFrom returns a tar archive of a path of a container.
func (c *Client) ContainerCopyFrom(ctx context.Context, containerID, path string) (io.ReadCloser, error) {
	copyResult, err := c.api.CopyFromContainer(ctx, containerID, client.CopyFromContainerOptions{SourcePath: path})
	if err != nil {
		return nil, fmt.Errorf("copying %s from container %s: %w", path, containerID[:shortIDLength], err)
	}
	return copyResult.Content, nil
}

// ContainerRemove stops a container and removes it. Its anonymous volumes stay. A
// container that does not exist any more is not an error.
func (c *Client) ContainerRemove(ctx context.Context, containerID string) error {
	_, err := c.api.ContainerStop(ctx, containerID, client.ContainerStopOptions{})
	if err != nil && !IsNotFound(err) {
		return fmt.Errorf("stopping container %s: %w", containerID[:shortIDLength], err)
	}
	_, err = c.api.ContainerRemove(ctx, containerID, client.ContainerRemoveOptions{Force: true})
	if err != nil && !IsNotFound(err) {
		return fmt.Errorf("removing container %s: %w", containerID[:shortIDLength], err)
	}
	return nil
}
