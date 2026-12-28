package compose

import (
	"context"
	"maps"
	"slices"

	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"

	"github.com/sntns/nemo/next/pkg/labels"
	"github.com/sntns/nemo/next/pkg/target"
)

const (
	defaultNetworkDriver = "bridge"
	// defaultVolumeDriver is the driver of a volume created without one.
	defaultVolumeDriver = "local"
	// defaultIPAMDriver is the IPAM driver of a network created without one.
	defaultIPAMDriver = "default"
)

// InspectNetworks looks up each network by its name, and lists the services that
// have a container on it.
func (compose *Orchestrator) InspectNetworks(ctx context.Context, networks []target.Network) ([]target.NetworkInspection, error) {
	dockerClient, err := compose.connect()
	if err != nil {
		return nil, err
	}
	inspections := make([]target.NetworkInspection, len(networks))
	for i, declaredNetwork := range networks {
		foundNetwork, err := dockerClient.NetworkFind(ctx, declaredNetwork.Name)
		if err != nil {
			return nil, err
		}
		if foundNetwork == nil {
			continue
		}
		inspections[i].Exists = true

		if foundNetwork.Labels[labels.Stack] == compose.stackName {
			inspections[i].OwnedByStack = true
			inspections[i].ID = foundNetwork.ID
			inspections[i].Network = target.Network{
				Name:       foundNetwork.Name,
				Hash:       foundNetwork.Labels[labels.Hash],
				Driver:     foundNetwork.Driver,
				Internal:   foundNetwork.Internal,
				Attachable: foundNetwork.Attachable,
				IPAM:       newInspectedIPAM(declaredNetwork.IPAM, foundNetwork.IPAM),
				Options:    foundNetwork.Options,
				Labels:     listDeclaredLabels(foundNetwork.Labels),
			}
			// Docker chose what the declaration leaves out: it is not a difference.
			if declaredNetwork.EnableIPv4 != nil {
				inspections[i].Network.EnableIPv4 = &foundNetwork.EnableIPv4
			}
			if declaredNetwork.EnableIPv6 != nil {
				inspections[i].Network.EnableIPv6 = &foundNetwork.EnableIPv6
			}
			if declaredNetwork.Driver == "" && foundNetwork.Driver == defaultNetworkDriver {
				inspections[i].Network.Driver = ""
			}
		}

		// A stopped container counts too. Docker removes the network all the
		// same, and the container then does not start on the new one.
		containers, err := dockerClient.ContainerList(ctx, client.Filters{}.Add("network", foundNetwork.Name))
		if err != nil {
			return nil, err
		}
		for _, summary := range containers {
			attachment := target.Attachment{
				Stack:        summary.Labels[labels.Stack],
				Installation: summary.Labels[labels.Installation],
				Service:      summary.Labels[labels.Service],
			}
			if attachment.Service == "" {
				attachment.Service = getContainerName(summary)
			}
			// A service may have several containers.
			if !slices.Contains(inspections[i].Attachments, attachment) {
				inspections[i].Attachments = append(inspections[i].Attachments, attachment)
			}
		}
	}
	return inspections, nil
}

// InspectVolumes looks up each volume by its name.
func (compose *Orchestrator) InspectVolumes(ctx context.Context, volumes []target.Volume) ([]target.VolumeInspection, error) {
	dockerClient, err := compose.connect()
	if err != nil {
		return nil, err
	}
	inspections := make([]target.VolumeInspection, len(volumes))
	for i, declaredVolume := range volumes {
		foundVolume, err := dockerClient.VolumeFind(ctx, declaredVolume.Name)
		if err != nil {
			return nil, err
		}
		if foundVolume == nil {
			continue
		}
		inspections[i].Exists = true

		if foundVolume.Labels[labels.Stack] == compose.stackName {
			inspections[i].OwnedByStack = true
			inspections[i].ID = foundVolume.Name
			inspections[i].Volume = target.Volume{
				Name:    foundVolume.Name,
				Hash:    foundVolume.Labels[labels.Hash],
				Driver:  foundVolume.Driver,
				Options: foundVolume.Options,
				Labels:  listDeclaredLabels(foundVolume.Labels),
			}
			// A driver that the declaration leaves out is not a difference:
			// Docker chose it.
			if declaredVolume.Driver == "" && foundVolume.Driver == defaultVolumeDriver {
				inspections[i].Volume.Driver = ""
			}
		}
	}
	return inspections, nil
}

// newInspectedIPAM returns the addresses of a network, without those that Docker chose
// because the declaration does not set them.
func newInspectedIPAM(declaredIPAM target.IPAM, foundIPAM network.IPAM) target.IPAM {
	var ipam target.IPAM
	if foundIPAM.Driver != defaultIPAMDriver || declaredIPAM.Driver != "" {
		ipam.Driver = foundIPAM.Driver
	}
	if len(foundIPAM.Options) > 0 {
		ipam.Options = foundIPAM.Options
	}
	for i, declaredPool := range declaredIPAM.Pools {
		if i >= len(foundIPAM.Config) {
			break
		}
		foundPool := foundIPAM.Config[i]
		pool := target.IPAMPool{Subnet: foundPool.Subnet}
		if declaredPool.IPRange.IsValid() {
			pool.IPRange = foundPool.IPRange
		}
		if declaredPool.Gateway.IsValid() {
			pool.Gateway = foundPool.Gateway
		}
		if len(foundPool.AuxAddress) > 0 {
			pool.AuxiliaryAddresses = foundPool.AuxAddress
		}
		ipam.Pools = append(ipam.Pools, pool)
	}
	return ipam
}

// listDeclaredLabels returns the labels of the declaration of a network or of a volume,
// without those that nemo adds, or that nemo 0.21 added.
func listDeclaredLabels(foundLabels map[string]string) map[string]string {
	declaredLabels := maps.Clone(foundLabels)
	for _, name := range []string{
		labels.Stack,
		labels.Bundle,
		labels.Version,
		labels.Orchestrator,
		labels.Revision,
		labels.Hash,
		projectLabel,
		"com.docker.compose.volume",
	} {
		delete(declaredLabels, name)
	}
	return declaredLabels
}
