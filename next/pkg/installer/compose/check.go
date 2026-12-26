package compose

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/moby/moby/api/types/volume"
	"github.com/moby/moby/client"

	"github.com/sntns/nemo/next/pkg/docker"
	"github.com/sntns/nemo/next/pkg/installer"
	"github.com/sntns/nemo/next/pkg/labels"
)

// checkExternalVolumes returns an error if a volume that gill does not create
// itself does not exist. Without this check, Docker would create an empty one.
func (d *Deployer) checkExternalVolumes(ctx context.Context, project *installer.Project) error {
	for _, volumeKey := range slices.Sorted(maps.Keys(project.Compose.Volumes)) {
		volumeConfig := project.Compose.Volumes[volumeKey]
		if !bool(volumeConfig.External) && !project.StackVolumes[volumeKey] {
			continue
		}
		existingVolume, err := d.dockerClient.VolumeFind(ctx, volumeConfig.Name)
		if err != nil {
			return err
		}
		if existingVolume == nil {
			return fmt.Errorf("volumes.%s: volume %s does not exist", volumeKey, volumeConfig.Name)
		}
	}
	return nil
}

// checkNetworks returns an error if an external network does not exist, or if
// the name of a network to create is that of a network outside the stack. A
// network that another installation of the stack created is accepted: they
// share it. If the declaration of a network changed, it also returns an error if a
// container outside the stack is on the network, because nemo cannot create the
// network again under that container.
func (d *Deployer) checkNetworks(ctx context.Context, project *installer.Project, networkSpecs []docker.NetworkSpec) error {
	networkIDs, err := d.listNetworkIDs(ctx)
	if err != nil {
		return err
	}
	for _, networkKey := range slices.Sorted(maps.Keys(project.Compose.Networks)) {
		networkConfig := project.Compose.Networks[networkKey]
		if bool(networkConfig.External) && networkIDs[networkConfig.Name] == "" {
			return fmt.Errorf("networks.%s: network %s does not exist", networkKey, networkConfig.Name)
		}
	}

	stackLabels := map[string]string{labels.Stack: project.Stack}
	for _, networkSpec := range networkSpecs {
		existingNetwork, err := d.dockerClient.NetworkFind(ctx, networkSpec.Name)
		if err != nil {
			return err
		}
		if existingNetwork != nil && !docker.HasLabels(existingNetwork.Labels, stackLabels) {
			return docker.NewNotOwnedError("network", networkSpec.Name, project.Stack)
		}
		if existingNetwork == nil || !hasDeclarationChanged(*existingNetwork, networkSpec) {
			continue
		}
		containers, err := d.dockerClient.ContainerList(ctx, client.Filters{}.Add("network", networkSpec.Name))
		if err != nil {
			return err
		}
		for _, containerSummary := range containers {
			if docker.HasLabels(containerSummary.Labels, stackLabels) {
				continue
			}
			containerName := containerSummary.ID
			if len(containerSummary.Names) > 0 {
				containerName = strings.TrimPrefix(containerSummary.Names[0], "/")
			}
			return fmt.Errorf("the declaration of network %s changed, but the network cannot be recreated because container %s, which does not belong to stack %s, uses it: disconnect the container from the network, then try again", networkSpec.Name, containerName, project.Stack)
		}
	}
	return nil
}

// checkVolumes returns an error if the name of a volume to create is that of a
// volume outside the stack, or of a volume with other options. A volume that
// another installation of the stack created is accepted, and so is one that a
// former installation left with its data.
func (d *Deployer) checkVolumes(ctx context.Context, project *installer.Project, volumeSpecs []*volume.Volume) error {
	stackLabels := map[string]string{labels.Stack: project.Stack}
	for _, volumeSpec := range volumeSpecs {
		existingVolume, err := d.dockerClient.VolumeFind(ctx, volumeSpec.Name)
		if err != nil {
			return err
		}
		if existingVolume == nil {
			continue
		}
		if !docker.HasLabels(existingVolume.Labels, stackLabels) {
			return docker.NewNotOwnedError("volume", volumeSpec.Name, project.Stack)
		}
		if !docker.IsSameVolume(existingVolume, volumeSpec) {
			return fmt.Errorf("volume %s already exists with different options: restore the previous options in the bundle, or remove the volume and its data yourself", volumeSpec.Name)
		}
	}
	return nil
}
