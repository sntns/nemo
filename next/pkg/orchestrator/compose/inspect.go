package compose

import (
	"context"
	"slices"

	"github.com/moby/moby/client"

	"github.com/sntns/nemo/next/pkg/labels"
	"github.com/sntns/nemo/next/pkg/target"
)

const (
	defaultNetworkDriver = "bridge"
	// defaultVolumeDriver is the driver of a volume created without one.
	defaultVolumeDriver = "local"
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
				Name:     foundNetwork.Name,
				Hash:     foundNetwork.Labels[labels.Hash],
				Driver:   foundNetwork.Driver,
				Internal: foundNetwork.Internal,
				Options:  foundNetwork.Options,
			}
			// A driver that the declaration leaves out is not a difference:
			// Docker chose it.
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
