package docker

import (
	"context"

	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/errdefs"
)

// Remove stops the container and removes it.
func (d *Driver) Remove(ctx context.Context, runReference driver.RunReference) error {
	dockerClient, err := d.connect()
	if err != nil {
		return err
	}
	foundContainer, err := findContainer(ctx, dockerClient, runReference)
	if err != nil {
		if errdefs.IsNotFound(err) {
			return nil
		}
		return err
	}
	return dockerClient.ContainerRemove(ctx, foundContainer.ID)
}
