package swarm

import (
	"cmp"
	"context"
	"maps"

	"github.com/moby/moby/client"

	"github.com/sntns/nemo/next/pkg/labels"
	"github.com/sntns/nemo/next/pkg/target"
)

const (
	defaultNetworkDriver = "overlay"
	// defaultVolumeDriver is the driver of a volume created without one.
	defaultVolumeDriver = "local"
	// overlayIDsOption is an option that Swarm adds to an overlay network.
	overlayIDsOption = "com.docker.network.driver.overlay.vxlanid_list"
)

// InspectNetworks looks up each network by its name in the Swarm, and lists the
// services attached to it. Only services can be on a network that nemo created,
// because it is not attachable by a container.
func (cluster *Orchestrator) InspectNetworks(ctx context.Context, networks []target.Network) ([]target.NetworkInspection, error) {
	dockerClient, err := cluster.connect()
	if err != nil {
		return nil, err
	}
	services, err := cluster.listSwarmServices(ctx, client.Filters{})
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

		if foundNetwork.Labels[labels.Stack] == cluster.stackName {
			inspections[i].OwnedByStack = true
			inspections[i].ID = foundNetwork.ID
			inspections[i].Network = target.Network{
				Name:     foundNetwork.Name,
				Hash:     foundNetwork.Labels[labels.Hash],
				Driver:   foundNetwork.Driver,
				Internal: foundNetwork.Internal,
				Options:  maps.Clone(foundNetwork.Options),
			}
			// A driver or an option that the declaration leaves out is not a
			// difference: Swarm chose it.
			if declaredNetwork.Driver == "" && foundNetwork.Driver == defaultNetworkDriver {
				inspections[i].Network.Driver = ""
			}
			if _, isDeclared := declaredNetwork.Options[overlayIDsOption]; !isDeclared {
				delete(inspections[i].Network.Options, overlayIDsOption)
			}
		}

		for _, service := range findServicesOnNetwork(services, foundNetwork.ID) {
			inspections[i].Attachments = append(inspections[i].Attachments, target.Attachment{
				Stack:        service.Spec.Labels[labels.Stack],
				Installation: service.Spec.Labels[labels.Installation],
				Service:      cmp.Or(service.Spec.Labels[labels.Service], service.Spec.Name),
			})
		}
	}
	return inspections, nil
}

// InspectVolumes looks up each volume by its name on the manager. On another
// node, Swarm creates the volume with the first task that mounts it there.
func (cluster *Orchestrator) InspectVolumes(ctx context.Context, volumes []target.Volume) ([]target.VolumeInspection, error) {
	dockerClient, err := cluster.connect()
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

		if foundVolume.Labels[labels.Stack] == cluster.stackName {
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
