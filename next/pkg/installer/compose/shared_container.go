package compose

import (
	"context"
	"slices"
	"strings"

	"github.com/moby/moby/api/types/container"

	"github.com/sntns/nemo/next/pkg/installer"
	"github.com/sntns/nemo/next/pkg/installer/compose/convert"
)

// resolveContainerNames returns a host configuration with the IDs of the containers
// whose network, ipc namespace, pid namespace or volumes it uses, instead of their
// names. firstContainerIDs has the ID of the first container of each service. The
// name of a container that is not in it, because it is not one of the project, stays.
func resolveContainerNames(project *installer.Project, hostConfig *container.HostConfig, firstContainerIDs map[string]string) *container.HostConfig {
	containerIDs := map[string]string{} // by the name of the container
	for serviceName, containerID := range firstContainerIDs {
		containerIDs[convert.ContainerName(project.Compose.Name, serviceName, 1)] = containerID
	}

	resolvedHost := *hostConfig
	networkOwner, isNetworkShared := strings.CutPrefix(string(hostConfig.NetworkMode), "container:")
	if isNetworkShared && containerIDs[networkOwner] != "" {
		resolvedHost.NetworkMode = container.NetworkMode("container:" + containerIDs[networkOwner])
	}
	ipcOwner, isIpcShared := strings.CutPrefix(string(hostConfig.IpcMode), "container:")
	if isIpcShared && containerIDs[ipcOwner] != "" {
		resolvedHost.IpcMode = container.IpcMode("container:" + containerIDs[ipcOwner])
	}
	pidOwner, isPidShared := strings.CutPrefix(string(hostConfig.PidMode), "container:")
	if isPidShared && containerIDs[pidOwner] != "" {
		resolvedHost.PidMode = container.PidMode("container:" + containerIDs[pidOwner])
	}
	resolvedHost.VolumesFrom = slices.Clone(hostConfig.VolumesFrom)
	for i, volumesFrom := range hostConfig.VolumesFrom {
		volumeOwner, mode, hasMode := strings.Cut(volumesFrom, ":")
		if containerIDs[volumeOwner] == "" {
			continue
		}
		resolvedHost.VolumesFrom[i] = containerIDs[volumeOwner]
		if hasMode {
			resolvedHost.VolumesFrom[i] += ":" + mode
		}
	}
	return &resolvedHost
}

// isSharedContainerReplaced reports whether a container of a service uses a namespace
// or the volumes of a container that was replaced since. Docker cannot give those of
// the new one to a container that exists. declaredHost is the host
// configuration of the service, and resolvedHost is what resolveContainerNames
// returns for it: what differs between them is what the service shares.
func (d *Deployer) isSharedContainerReplaced(ctx context.Context, existingContainers []container.Summary, declaredHost, resolvedHost *container.HostConfig) (bool, error) {
	sharesNetwork := declaredHost.NetworkMode != resolvedHost.NetworkMode
	sharesIpc := declaredHost.IpcMode != resolvedHost.IpcMode
	sharesPid := declaredHost.PidMode != resolvedHost.PidMode
	sharesVolumes := !slices.Equal(declaredHost.VolumesFrom, resolvedHost.VolumesFrom)
	if !sharesNetwork && !sharesIpc && !sharesPid && !sharesVolumes {
		return false, nil
	}

	for _, existingContainer := range existingContainers {
		inspectedContainer, err := d.dockerClient.ContainerInspect(ctx, existingContainer.ID)
		if err != nil {
			return false, err
		}
		existingHost := inspectedContainer.HostConfig
		if sharesNetwork && existingHost.NetworkMode != resolvedHost.NetworkMode {
			return true, nil
		}
		if sharesIpc && existingHost.IpcMode != resolvedHost.IpcMode {
			return true, nil
		}
		if sharesPid && existingHost.PidMode != resolvedHost.PidMode {
			return true, nil
		}
		if sharesVolumes && !slices.Equal(existingHost.VolumesFrom, resolvedHost.VolumesFrom) {
			return true, nil
		}
	}
	return false, nil
}
