package swarm

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/moby/moby/api/types/volume"
	"github.com/moby/moby/client"

	"github.com/sntns/nemo/next/pkg/docker"
	"github.com/sntns/nemo/next/pkg/installer"
	"github.com/sntns/nemo/next/pkg/labels"
)

// checkNetworks returns an error if an external network does not exist, or if
// the name of a network to create is that of a network outside the stack, or of a
// network with another declaration. A network that another installation of the stack
// created is accepted: they share it.
func (d *Deployer) checkNetworks(ctx context.Context, project *installer.Project, networkSpecs []docker.NetworkSpec) error {
	existingNetworks, err := d.dockerClient.NetworkList(ctx, client.Filters{})
	if err != nil {
		return err
	}
	existingNetworkNames := []string{}
	for _, existingNetwork := range existingNetworks {
		existingNetworkNames = append(existingNetworkNames, existingNetwork.Name)
	}
	for _, networkKey := range slices.Sorted(maps.Keys(project.Compose.Networks)) {
		networkConfig := project.Compose.Networks[networkKey]
		if bool(networkConfig.External) && !slices.Contains(existingNetworkNames, networkConfig.Name) {
			return fmt.Errorf("networks.%s: network %s does not exist", networkKey, networkConfig.Name)
		}
	}

	stackLabels := map[string]string{labels.Stack: project.Stack}
	for _, networkSpec := range networkSpecs {
		existingNetwork, err := d.dockerClient.NetworkFind(ctx, networkSpec.Name)
		if err != nil {
			return err
		}
		if existingNetwork == nil {
			continue
		}
		if !docker.HasLabels(existingNetwork.Labels, stackLabels) {
			return docker.NewNotOwnedError("network", networkSpec.Name, project.Stack)
		}

		// A network that an earlier gill created has no hash, and one that nemo
		// created has another hash: they are accepted as they are.
		isCreatedByGill := existingNetwork.Labels[labels.Installation] != ""
		existingHash := existingNetwork.Labels[labels.Hash]
		if isCreatedByGill && existingHash != "" && existingHash != networkSpec.Options.Labels[labels.Hash] {
			return fmt.Errorf("network %s already exists with different options: restore the previous options in the bundle, or uninstall the installations that use the network", networkSpec.Name)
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
