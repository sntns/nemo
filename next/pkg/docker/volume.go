package docker

import (
	"context"
	"fmt"
	"maps"

	"github.com/moby/moby/api/types/volume"
	"github.com/moby/moby/client"
)

// VolumeCreate creates a volume.
func (c *Client) VolumeCreate(ctx context.Context, spec *volume.Volume) error {
	_, err := c.api.VolumeCreate(ctx, client.VolumeCreateOptions{
		Name:       spec.Name,
		Driver:     spec.Driver,
		DriverOpts: spec.Options,
		Labels:     spec.Labels,
	})
	if err != nil {
		return fmt.Errorf("creating volume %s: %w", spec.Name, err)
	}
	return nil
}

// VolumeFind returns the volume that has this name, or nil.
func (c *Client) VolumeFind(ctx context.Context, name string) (*volume.Volume, error) {
	inspectResult, err := c.api.VolumeInspect(ctx, name, client.VolumeInspectOptions{})
	if IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("inspecting volume %s: %w", name, err)
	}
	return &inspectResult.Volume, nil
}

// IsSameVolume reports whether a volume has the driver and the options of a spec.
func IsSameVolume(existingVolume, spec *volume.Volume) bool {
	expectedDriver := spec.Driver
	if expectedDriver == "" {
		// It is the driver that Docker uses if none is given.
		expectedDriver = "local"
	}
	return existingVolume.Driver == expectedDriver && maps.Equal(existingVolume.Options, spec.Options)
}
