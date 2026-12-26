package compose

import (
	"archive/tar"
	"bytes"
	"context"
	"fmt"
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/client"

	"github.com/sntns/nemo/next/pkg/docker"
	"github.com/sntns/nemo/next/pkg/installer"
	"github.com/sntns/nemo/next/pkg/installer/compose/convert"
	"github.com/sntns/nemo/next/pkg/labels"
)

// createContainer creates a container of a service, with its configs and its
// secrets. It does not start the container.
func (d *Deployer) createContainer(ctx context.Context, project *installer.Project, serviceSpec *convert.ServiceSpec, number int, containerName string, mounts []mount.Mount) (string, error) {
	containerConfig := *serviceSpec.Config
	containerConfig.Labels = labels.Merge(containerConfig.Labels, map[string]string{
		convert.NumberLabel:     strconv.Itoa(number),
		convert.ConfigHashLabel: serviceSpec.Hash,
		labels.Hash:             serviceSpec.Hash,
		labels.Revision:         project.Revision,
		labels.Version:          project.Version,
	})
	hostConfig := *serviceSpec.Host
	hostConfig.Mounts = mounts

	containerID, err := d.dockerClient.ContainerCreate(ctx, client.ContainerCreateOptions{
		Name:             containerName,
		Config:           &containerConfig,
		HostConfig:       &hostConfig,
		NetworkingConfig: serviceSpec.Networking,
		Platform:         serviceSpec.Platform,
	})
	if err != nil {
		return "", err
	}
	if len(serviceSpec.Files) == 0 {
		return containerID, nil
	}

	// Copy the configs and the secrets into the container before it starts, as
	// docker compose does. A bind mount is not possible: its path would be on
	// the machine of Docker, and the files are in the container of gill.
	//
	// Docker does not copy to the root of a read-only container, but it does into
	// its writable volumes.
	filesByDirectory := map[string][]convert.File{}
	for _, file := range serviceSpec.Files {
		directory := "/"
		if hostConfig.ReadonlyRootfs {
			volumePath, isWritable := findWritableVolume(mounts, file.Path)
			if !isWritable {
				return "", fmt.Errorf("%s is not in a writable volume of the read-only container", file.Path)
			}
			directory = volumePath
		}
		filesByDirectory[directory] = append(filesByDirectory[directory], file)
	}
	for _, directory := range slices.Sorted(maps.Keys(filesByDirectory)) {
		var archive bytes.Buffer
		archiveWriter := tar.NewWriter(&archive)
		for _, file := range filesByDirectory[directory] {
			header := &tar.Header{
				Name: strings.TrimPrefix(strings.TrimPrefix(file.Path, directory), "/"),
				Mode: int64(file.Mode),
				Size: int64(len(file.Data)),
				Uid:  file.UID,
				Gid:  file.GID,
			}
			if err := archiveWriter.WriteHeader(header); err != nil {
				return "", err
			}
			if _, err := archiveWriter.Write(file.Data); err != nil {
				return "", err
			}
		}
		if err := archiveWriter.Close(); err != nil {
			return "", err
		}
		if err := d.dockerClient.ContainerCopy(ctx, containerID, directory, &archive); err != nil {
			return "", err
		}
	}
	return containerID, nil
}

// findWritableVolume returns the path of the volume or of the bind mount that has a
// file. isWritable is false if there is none, or if it is read-only. A tmpfs is not
// one: it is empty when the container starts, and the file would be lost.
func findWritableVolume(mounts []mount.Mount, filePath string) (volumePath string, isWritable bool) {
	for _, serviceMount := range mounts {
		mountPath := path.Clean(serviceMount.Target)
		if !strings.HasPrefix(filePath, mountPath+"/") {
			continue
		}
		if serviceMount.ReadOnly || serviceMount.Type == mount.TypeTmpfs {
			return "", false
		}
		if len(mountPath) > len(volumePath) {
			volumePath = mountPath
		}
	}
	return volumePath, volumePath != ""
}

// recreateContainer replaces a container by a new one, and starts it. It
// creates the new container before it removes the old one, as docker compose
// does. If Docker refuses the new one, or if gill is stopped, one of the two
// still has the anonymous volumes.
func (d *Deployer) recreateContainer(ctx context.Context, project *installer.Project, serviceSpec *convert.ServiceSpec, number int, oldContainerID string) (string, error) {
	mounts := serviceSpec.Host.Mounts
	if !serviceSpec.IsJob {
		oldContainer, err := d.dockerClient.ContainerInspect(ctx, oldContainerID)
		if err != nil {
			return "", err
		}
		mounts = inheritAnonymousVolumes(mounts, oldContainer)
	}

	containerName := convert.ContainerName(project.Compose.Name, serviceSpec.Name, number)
	temporaryName := oldContainerID[:12] + "_" + containerName
	newContainerID, err := d.createContainer(ctx, project, serviceSpec, number, temporaryName, mounts)
	if err != nil {
		return "", err
	}
	if err := d.removeContainer(ctx, oldContainerID, serviceSpec.IsJob); err != nil {
		return "", err
	}
	if _, err := d.dockerClient.API().ContainerRename(ctx, newContainerID, client.ContainerRenameOptions{NewName: containerName}); err != nil {
		return "", fmt.Errorf("renaming the new container to %s: %w", containerName, err)
	}
	if err := d.dockerClient.ContainerStart(ctx, newContainerID); err != nil {
		return "", err
	}
	return newContainerID, nil
}

// inheritAnonymousVolumes returns the mounts of a container that replaces
// another one. As with docker compose, the new container takes the anonymous
// volumes of the old one, because they have its data. They come from the
// service or from the image.
func inheritAnonymousVolumes(serviceMounts []mount.Mount, oldContainer container.InspectResponse) []mount.Mount {
	mounts := slices.Clone(serviceMounts)
	for _, oldMount := range oldContainer.Mounts {
		if oldMount.Type != mount.TypeVolume {
			continue
		}
		mountIndex := slices.IndexFunc(mounts, func(serviceMount mount.Mount) bool {
			return serviceMount.Target == oldMount.Destination
		})
		if mountIndex >= 0 {
			// A mount without a source is an anonymous volume.
			if mounts[mountIndex].Type == mount.TypeVolume && mounts[mountIndex].Source == "" {
				mounts[mountIndex].Source = oldMount.Name
			}
			continue
		}
		_, declaredByImage := oldContainer.Config.Volumes[oldMount.Destination]
		if declaredByImage {
			mounts = append(mounts, mount.Mount{
				Type:   mount.TypeVolume,
				Source: oldMount.Name,
				Target: oldMount.Destination,
			})
		}
	}
	return mounts
}

// removeContainer stops a container and removes it. Unlike ContainerRemove of the
// Docker client, it also removes the anonymous volumes of the container if
// removeAnonymousVolumes is true. recreateContainer asks for it for a job, whose
// next run creates new ones.
func (d *Deployer) removeContainer(ctx context.Context, containerID string, removeAnonymousVolumes bool) error {
	_, err := d.dockerClient.API().ContainerStop(ctx, containerID, client.ContainerStopOptions{})
	if err != nil && !docker.IsNotFound(err) {
		return fmt.Errorf("stopping container %s: %w", containerID[:12], err)
	}
	_, err = d.dockerClient.API().ContainerRemove(ctx, containerID, client.ContainerRemoveOptions{
		Force:         true,
		RemoveVolumes: removeAnonymousVolumes,
	})
	if err != nil && !docker.IsNotFound(err) {
		return fmt.Errorf("removing container %s: %w", containerID[:12], err)
	}
	return nil
}
