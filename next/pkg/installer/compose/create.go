package compose

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/moby/moby/api/types/volume"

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

// createNetworks creates the networks that do not exist. As docker compose does, it
// creates a network again if its declaration changed.
func (d *Deployer) createNetworks(ctx context.Context, project *installer.Project, networkSpecs []docker.NetworkSpec) error {
	for _, networkSpec := range networkSpecs {
		resource := "network:" + networkSpec.Name
		existingNetwork, err := d.dockerClient.NetworkFind(ctx, networkSpec.Name)
		if err != nil {
			return err
		}
		if existingNetwork != nil && hasDeclarationChanged(*existingNetwork, networkSpec) {
			d.emitStep(resource, event.Working, "recreating")
			if err := d.recreateNetwork(ctx, project, *existingNetwork, networkSpec); err != nil {
				return err
			}
			d.emitStep(resource, event.Done, "recreated")
			continue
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
