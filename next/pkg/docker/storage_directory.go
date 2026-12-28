package docker

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/rand"
	"fmt"
	"io/fs"
	"path"
	"strings"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/api/types/volume"
	"github.com/moby/moby/client"

	"github.com/sntns/nemo/next/pkg/target"
)

// provisionPath is where the temporary container mounts the storage.
const provisionPath = "/provision"

// StorageDirectoryCreate creates the directory of a volume in its storage, such as
// an NFS share. Docker has no request for this. So this function creates a
// temporary volume of the storage and a container that mounts it, and copies the
// directory into the container. The container never starts, so any image will do.
// It does not change a directory that exists.
func (c *Client) StorageDirectoryCreate(ctx context.Context, imageName, registryAuth string, provision target.VolumeProvision) error {
	directory := path.Clean(provision.Directory)
	if !fs.ValidPath(directory) || directory == "." {
		return fmt.Errorf("invalid directory %q: expected the path of a directory in the storage", provision.Directory)
	}

	// Volume
	temporaryName := "nemo-provision-" + rand.Text()
	err := c.VolumeCreate(ctx, &volume.Volume{
		Name:    temporaryName,
		Driver:  provision.Volume.Driver,
		Options: provision.Volume.Options,
	})
	if err != nil {
		return err
	}
	defer func() {
		_, _ = c.api.VolumeRemove(context.WithoutCancel(ctx), temporaryName, client.VolumeRemoveOptions{}) //nolint:errcheck // a volume left behind does not stop the installation
	}()

	// Container
	if err := c.ImageEnsure(ctx, imageName, "", registryAuth); err != nil {
		return err
	}
	containerID, err := c.ContainerCreate(ctx, client.ContainerCreateOptions{
		Name: temporaryName,
		Config: &container.Config{
			Image: imageName,
			// Docker refuses a container without a command, and the image may have none.
			Cmd: []string{"provision"},
		},
		HostConfig: &container.HostConfig{
			Mounts: []mount.Mount{
				{
					Type:   mount.TypeVolume,
					Source: temporaryName,
					Target: provisionPath,
				},
			},
		},
	})
	if err != nil {
		return err
	}
	defer func() {
		_ = c.ContainerRemove(context.WithoutCancel(ctx), containerID) //nolint:errcheck // a container left behind does not stop the installation
	}()

	// Archive. It has the directory and its parents, but not those that exist: a copy
	// would change their owner and their mode, and the data in them would become
	// unreadable for the service that uses it.
	var archive bytes.Buffer
	archiveWriter := tar.NewWriter(&archive)
	hasMissingDirectory := false
	directoryNames := strings.Split(directory, "/")
	for i := range directoryNames {
		directoryPath := strings.Join(directoryNames[:i+1], "/")
		_, err := c.api.ContainerStatPath(ctx, containerID, client.ContainerStatPathOptions{Path: path.Join(provisionPath, directoryPath)})
		if err == nil {
			continue
		}
		if !IsNotFound(err) {
			return fmt.Errorf("looking for the directory %s in the storage: %w", directoryPath, err)
		}
		hasMissingDirectory = true
		header := &tar.Header{
			Typeflag: tar.TypeDir,
			Name:     directoryPath + "/",
			Mode:     0o755,
		}
		if err := archiveWriter.WriteHeader(header); err != nil {
			return err
		}
	}
	if err := archiveWriter.Close(); err != nil {
		return err
	}
	if !hasMissingDirectory {
		return nil
	}

	_, err = c.api.CopyToContainer(ctx, containerID, client.CopyToContainerOptions{
		DestinationPath: provisionPath,
		Content:         &archive,
	})
	if err != nil {
		return fmt.Errorf("creating the directory %s in the storage: %w", provision.Directory, err)
	}
	return nil
}
