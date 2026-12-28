package compose

import (
	"cmp"
	"context"
	"fmt"

	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/api/types/volume"
	"github.com/moby/moby/client"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/labels"
	"github.com/sntns/nemo/next/pkg/target"
)

// CreateNetwork creates a network of the stack. It is a bridge network, unless
// its declaration names another driver.
func (compose *Orchestrator) CreateNetwork(ctx context.Context, declaredNetwork target.Network) error {
	_, err := compose.createDockerNetwork(ctx, declaredNetwork.Name, compose.buildNetworkOptions(declaredNetwork))
	return err
}

func (compose *Orchestrator) buildNetworkOptions(declaredNetwork target.Network) client.NetworkCreateOptions {
	return client.NetworkCreateOptions{
		Driver:     cmp.Or(declaredNetwork.Driver, defaultNetworkDriver),
		Internal:   declaredNetwork.Internal,
		Attachable: declaredNetwork.Attachable,
		EnableIPv4: declaredNetwork.EnableIPv4,
		EnableIPv6: declaredNetwork.EnableIPv6,
		IPAM:       convertIPAM(declaredNetwork.IPAM),
		Options:    declaredNetwork.Options,
		// The labels of nemo win: they tell whose network it is.
		Labels: labels.Merge(declaredNetwork.Labels, map[string]string{
			labels.Stack:        compose.stackName,
			labels.Hash:         declaredNetwork.Hash,
			labels.Orchestrator: Name,
			projectLabel:        compose.stackName,
		}),
	}
}

// convertIPAM returns nil if the declaration leaves the addresses to Docker.
func convertIPAM(declaredIPAM target.IPAM) *network.IPAM {
	if declaredIPAM.Driver == "" && len(declaredIPAM.Options) == 0 && len(declaredIPAM.Pools) == 0 {
		return nil
	}
	ipam := &network.IPAM{
		Driver:  declaredIPAM.Driver,
		Options: declaredIPAM.Options,
	}
	for _, pool := range declaredIPAM.Pools {
		ipam.Config = append(ipam.Config, network.IPAMConfig{
			Subnet:     pool.Subnet,
			IPRange:    pool.IPRange,
			Gateway:    pool.Gateway,
			AuxAddress: pool.AuxiliaryAddresses,
		})
	}
	return ipam
}

func (compose *Orchestrator) createDockerNetwork(ctx context.Context, networkName string, options client.NetworkCreateOptions) (networkID string, err error) {
	dockerClient, err := compose.connect()
	if err != nil {
		return "", err
	}
	createdNetwork, err := dockerClient.API().NetworkCreate(ctx, networkName, options)
	if errdefs.IsConflict(err) || errdefs.IsAlreadyExists(err) {
		return "", errdefs.Errorf(errdefs.ErrAlreadyExists, "network %s already exists", networkName)
	}
	if err != nil {
		return "", fmt.Errorf("creating network %s: %w", networkName, err)
	}
	return createdNetwork.ID, nil
}

// CreateVolume creates a volume of the stack.
func (compose *Orchestrator) CreateVolume(ctx context.Context, declaredVolume target.Volume) error {
	dockerClient, err := compose.connect()
	if err != nil {
		return err
	}
	// Docker does not refuse to create a volume that exists: it returns that one.
	existingVolume, err := dockerClient.VolumeFind(ctx, declaredVolume.Name)
	if err != nil {
		return err
	}
	if existingVolume != nil {
		return errdefs.Errorf(errdefs.ErrAlreadyExists, "volume %s already exists", declaredVolume.Name)
	}
	return dockerClient.VolumeCreate(ctx, &volume.Volume{
		Name:    declaredVolume.Name,
		Driver:  declaredVolume.Driver,
		Options: declaredVolume.Options,
		Labels: labels.Merge(declaredVolume.Labels, map[string]string{
			labels.Stack:        compose.stackName,
			labels.Hash:         declaredVolume.Hash,
			labels.Orchestrator: Name,
			projectLabel:        compose.stackName,
		}),
	})
}
