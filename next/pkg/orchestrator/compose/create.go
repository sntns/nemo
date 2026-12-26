package compose

import (
	"cmp"
	"context"
	"fmt"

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
		Driver:   cmp.Or(declaredNetwork.Driver, defaultNetworkDriver),
		Internal: declaredNetwork.Internal,
		Options:  declaredNetwork.Options,
		Labels: map[string]string{
			labels.Stack:        compose.stackName,
			labels.Hash:         declaredNetwork.Hash,
			labels.Orchestrator: Name,
			projectLabel:        compose.stackName,
		},
	}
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
		Labels: map[string]string{
			labels.Stack:        compose.stackName,
			labels.Hash:         declaredVolume.Hash,
			labels.Orchestrator: Name,
			projectLabel:        compose.stackName,
		},
	})
}
