package swarm

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/moby/moby/api/types/swarm"
	"github.com/moby/moby/api/types/volume"
	"github.com/moby/moby/client"

	"github.com/sntns/nemo/next/pkg/docker"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/installer"
)

// createVolumes creates the volumes that do not exist. If the type of a volume
// needs a directory, it creates the directory first. It never changes a volume
// that exists, because it has data.
func (d *Deployer) createVolumes(ctx context.Context, project *installer.Project, volumeSpecs []*volume.Volume) error {
	for _, volumeSpec := range volumeSpecs {
		resource := "volume:" + volumeSpec.Name
		existingVolume, err := d.dockerClient.VolumeFind(ctx, volumeSpec.Name)
		if err != nil {
			return err
		}
		if existingVolume != nil {
			d.emitStep(resource, event.Unchanged, "")
			continue
		}

		provision, ok := project.VolumeProvisions[volumeSpec.Name]
		if ok {
			d.emitStep(resource, event.Working, "creating directory "+provision.Directory)
			login, err := project.Logins.EncodeLogin(project.InvocationImage)
			if err != nil {
				return fmt.Errorf("volume %s: %w", volumeSpec.Name, err)
			}
			if err := d.dockerClient.StorageDirectoryCreate(ctx, project.InvocationImage, login, provision); err != nil {
				return fmt.Errorf("volume %s: %w", volumeSpec.Name, err)
			}
		}
		if err := d.dockerClient.VolumeCreate(ctx, volumeSpec); err != nil {
			return err
		}
		d.emitStep(resource, event.Done, "created")
	}
	return nil
}

// createStackVolumeDirectories creates the directories of the volumes that nemo created
// for the stack, if their type needs one. nemo cannot create them: it has no image to run
// on the target before the first installer.
func (d *Deployer) createStackVolumeDirectories(ctx context.Context, project *installer.Project) error {
	for _, volumeKey := range slices.Sorted(maps.Keys(project.StackVolumes)) {
		volumeName := project.Compose.Volumes[volumeKey].Name
		provision, ok := project.VolumeProvisions[volumeName]
		if !ok {
			continue
		}
		login, err := project.Logins.EncodeLogin(project.InvocationImage)
		if err != nil {
			return fmt.Errorf("volume %s: %w", volumeName, err)
		}
		if err := d.dockerClient.StorageDirectoryCreate(ctx, project.InvocationImage, login, provision); err != nil {
			return fmt.Errorf("volume %s: %w", volumeName, err)
		}
	}
	return nil
}

// createNetworks creates the networks that do not exist.
func (d *Deployer) createNetworks(ctx context.Context, networkSpecs []docker.NetworkSpec) error {
	for _, networkSpec := range networkSpecs {
		resource := "network:" + networkSpec.Name
		existingNetwork, err := d.dockerClient.NetworkFind(ctx, networkSpec.Name)
		if err != nil {
			return err
		}
		if existingNetwork != nil {
			d.emitStep(resource, event.Unchanged, "")
			continue
		}
		if err := d.dockerClient.NetworkCreate(ctx, networkSpec); err != nil {
			return err
		}
		d.emitStep(resource, event.Done, "created")
	}
	return nil
}

// createConfigs creates the configs that do not exist. One that exists has the
// right content, because its name has the hash of the content. It returns the
// IDs of all the configs of the Swarm by their name, not only of those that it
// created.
func (d *Deployer) createConfigs(ctx context.Context, configSpecs []swarm.ConfigSpec) (map[string]string, error) {
	listResult, err := d.dockerClient.API().ConfigList(ctx, client.ConfigListOptions{})
	if err != nil {
		return nil, fmt.Errorf("listing configs: %w", err)
	}
	configIDs := map[string]string{}
	for _, existingConfig := range listResult.Items {
		configIDs[existingConfig.Spec.Name] = existingConfig.ID
	}

	for _, configSpec := range configSpecs {
		resource := "config:" + configSpec.Name
		_, exists := configIDs[configSpec.Name]
		if exists {
			d.emitStep(resource, event.Unchanged, "")
			continue
		}
		createdConfig, err := d.dockerClient.API().ConfigCreate(ctx, client.ConfigCreateOptions{Spec: configSpec})
		if err != nil {
			return nil, fmt.Errorf("creating config %s: %w", configSpec.Name, err)
		}
		configIDs[configSpec.Name] = createdConfig.ID
		d.emitStep(resource, event.Done, "created")
	}
	return configIDs, nil
}

// createSecrets creates the secrets that do not exist. One that exists has the
// right content, because its name has the hash of the content. It returns the
// IDs of all the secrets of the Swarm by their name, not only of those that it
// created.
func (d *Deployer) createSecrets(ctx context.Context, secretSpecs []swarm.SecretSpec) (map[string]string, error) {
	listResult, err := d.dockerClient.API().SecretList(ctx, client.SecretListOptions{})
	if err != nil {
		return nil, fmt.Errorf("listing secrets: %w", err)
	}
	secretIDs := map[string]string{}
	for _, existingSecret := range listResult.Items {
		secretIDs[existingSecret.Spec.Name] = existingSecret.ID
	}

	for _, secretSpec := range secretSpecs {
		resource := "secret:" + secretSpec.Name
		_, exists := secretIDs[secretSpec.Name]
		if exists {
			d.emitStep(resource, event.Unchanged, "")
			continue
		}
		createdSecret, err := d.dockerClient.API().SecretCreate(ctx, client.SecretCreateOptions{Spec: secretSpec})
		if err != nil {
			return nil, fmt.Errorf("creating secret %s: %w", secretSpec.Name, err)
		}
		secretIDs[secretSpec.Name] = createdSecret.ID
		d.emitStep(resource, event.Done, "created")
	}
	return secretIDs, nil
}
