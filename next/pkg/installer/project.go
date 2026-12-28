package installer

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/compose-spec/compose-go/v2/types"

	"github.com/sntns/nemo/next/internal/decode"
	"github.com/sntns/nemo/next/pkg/cnab"
	"github.com/sntns/nemo/next/pkg/contract"
	"github.com/sntns/nemo/next/pkg/labels"
	"github.com/sntns/nemo/next/pkg/status"
	"github.com/sntns/nemo/next/pkg/target"
)

const (
	// appDirectory is the directory of the relative paths of a compose document.
	appDirectory = "/cnab/app"
	// volumeTypeExtension is the extension by which a bundle gives a type to a
	// volume. The target defines the driver and the options of each type.
	volumeTypeExtension = "x-nemo-volume"
)

// Project is what gill deploys: the compose project of one installation.
type Project struct {
	Installation
	// Compose is the rendered project. Its name is that of the stack. The
	// networks that nemo created for the stack are external in it. The configs
	// and the secrets have their content, wherever it comes from. See
	// IsContentMissing for the exception.
	Compose *types.Project
	// ServiceLevels has the names of the services, in the order of their
	// depends_on. The services of a level only need services of the levels
	// before it.
	ServiceLevels [][]string
	// StackVolumes has the keys of the volumes that nemo created for the stack.
	// gill must not create them. Unlike the networks, they are not external in
	// Compose: Swarm creates a volume again on each node that mounts it, and an
	// external volume has no driver and no options to create it with.
	StackVolumes map[string]bool
	// VolumeProvisions has the directory to create before a volume, by the name
	// of the volume.
	VolumeProvisions map[string]target.VolumeProvision
	// InvocationImage is the image of the installer. It also creates these
	// directories.
	InvocationImage string
	Logins          Logins
	// ForceRecreate restarts every service, even if nothing changed.
	ForceRecreate bool
}

// Labels returns the labels of everything that the installation has on its
// target.
func (p *Project) Labels() map[string]string {
	return map[string]string{
		labels.Stack:        p.Stack,
		labels.Installation: p.Name,
		labels.Bundle:       p.Bundle,
	}
}

// IsContentMissing reports whether the content of a config or of a secret is
// unknown. The content may be in a credential, and an action such as
// io.cnab.status may run without this credential. It may also be in the image of the
// installer, which ValidateOperation does not have.
func IsContentMissing(object types.FileObjectConfig) bool {
	return !bool(object.External) && object.Content == "" && (object.Environment != "" || object.File != "")
}

// volumeTypeSettings is the content of volumeTypeExtension.
type volumeTypeSettings struct {
	Type    string   `json:"type"`
	Options []string `json:"options,omitempty"`
}

// newProject renders the compose document of the bundle. ${REGION} is replaced
// by the parameter that the bundle puts in the variable REGION. A credential is
// never replaced this way: the containers only get it through a secret.
func (operation Operation) newProject(ctx context.Context, parameters nemoParameters) (*Project, error) {
	if operation.Bundle.Compose == nil {
		return nil, fmt.Errorf("bundle %s has no extension %s: it was not built for the installer of nemo", operation.Bundle.Name, contract.ComposeKey)
	}
	variables, err := operation.buildVariables()
	if err != nil {
		return nil, err
	}
	if err := operation.Bundle.Compose.CheckOverride(parameters.override); err != nil {
		return nil, err
	}
	composeProject, err := operation.Bundle.Compose.Load(ctx, operation.Installation.Stack, appDirectory, variables, parameters.override, !operation.hasNoImage)
	if err != nil {
		return nil, fmt.Errorf("loading the compose project of %s: %w", operation.Bundle.Name, err)
	}

	// The other actions do not need the content of the configs and of the
	// secrets.
	if operation.Action == cnab.ActionInstall || operation.Action == cnab.ActionUpgrade || operation.Action == status.Action {
		if err := operation.readConfigContents(composeProject); err != nil {
			return nil, err
		}
		if err := operation.readSecretContents(composeProject); err != nil {
			return nil, err
		}
	}
	if err := operation.pinImages(composeProject); err != nil {
		return nil, err
	}

	// The networks and the volumes that nemo created for the stack already exist.
	// The networks are all in StackNetworks. The manifest may change their name.
	for networkKey, network := range composeProject.Networks {
		manifestNetwork, ok := parameters.networks[networkKey]
		if ok {
			hasDeclaredName, err := operation.Bundle.Compose.HasDeclaredName("networks", networkKey, parameters.override)
			if err != nil {
				return nil, err
			}
			if manifestNetwork.External != nil {
				// As for compose, the default name of an external network is its key.
				if !hasDeclaredName && *manifestNetwork.External && network.Name == operation.Installation.Stack+"_"+networkKey {
					network.Name = networkKey
				} else if !hasDeclaredName && !*manifestNetwork.External && network.Name == networkKey {
					network.Name = operation.Installation.Stack + "_" + networkKey
				}
				network.External = types.External(*manifestNetwork.External)
			}
			if manifestNetwork.Name != "" {
				network.Name = manifestNetwork.Name
			}
			composeProject.Networks[networkKey] = network
		}
		if slices.Contains(operation.Settings.StackNetworks, network.Name) {
			network.External = true
			composeProject.Networks[networkKey] = network
		}
	}
	// nemo creates the volumes that the manifest lists, and those to which the
	// bundle gives a name. The manifest may also change the first ones: they are in
	// the parameter nemo-volumes. The second ones are only in StackVolumes.
	stackVolumes := map[string]bool{}
	for volumeKey, volume := range composeProject.Volumes {
		manifestVolume, ok := parameters.volumes[volumeKey]
		if ok {
			hasDeclaredName, err := operation.Bundle.Compose.HasDeclaredName("volumes", volumeKey, parameters.override)
			if err != nil {
				return nil, err
			}
			if manifestVolume.External != nil {
				if !hasDeclaredName && *manifestVolume.External && volume.Name == operation.Installation.Stack+"_"+volumeKey {
					volume.Name = volumeKey
				} else if !hasDeclaredName && !*manifestVolume.External && volume.Name == volumeKey {
					volume.Name = operation.Installation.Stack + "_" + volumeKey
				}
				volume.External = types.External(*manifestVolume.External)
			}
			if manifestVolume.Name != "" {
				volume.Name = manifestVolume.Name
			}
			if bool(volume.External) || manifestVolume.Driver != "" {
				volume.Driver = manifestVolume.Driver
				volume.DriverOpts = manifestVolume.Options
				delete(volume.Extensions, volumeTypeExtension)
			} else if len(manifestVolume.Options) > 0 {
				volume.DriverOpts = labels.Merge(volume.DriverOpts, manifestVolume.Options)
				delete(volume.Extensions, volumeTypeExtension)
			}
			if len(manifestVolume.Labels) > 0 {
				volume.Labels = labels.Merge(volume.Labels, manifestVolume.Labels)
			}
			composeProject.Volumes[volumeKey] = volume
			if !volume.External {
				stackVolumes[volumeKey] = true
			}
		}
		if slices.Contains(operation.Settings.StackVolumes, volume.Name) && !bool(volume.External) {
			stackVolumes[volumeKey] = true
		}
	}

	volumeProvisions := map[string]target.VolumeProvision{}
	for _, volumeKey := range slices.Sorted(maps.Keys(composeProject.Volumes)) {
		volume := composeProject.Volumes[volumeKey]
		extension, ok := volume.Extensions[volumeTypeExtension]
		if !ok {
			continue
		}
		extensionPath := fmt.Sprintf("volumes.%s.%s", volumeKey, volumeTypeExtension)
		var settings volumeTypeSettings
		if err := decode.Strict(extension, &settings); err != nil {
			return nil, fmt.Errorf("%s: %w", extensionPath, err)
		}
		if volume.External || volume.Driver != "" || len(volume.DriverOpts) > 0 {
			return nil, fmt.Errorf("%s: a volume with a type cannot be external or have a driver: the target sets the driver of each type", extensionPath)
		}
		volumeType, ok := parameters.volumeTypes[settings.Type]
		if !ok {
			knownTypes := strings.Join(slices.Sorted(maps.Keys(parameters.volumeTypes)), ", ")
			return nil, fmt.Errorf("%s: the target has no volume type %q (available types: %s)", extensionPath, settings.Type, knownTypes)
		}
		renderedType, err := volumeType.Render(operation.Installation.Stack, volumeKey, settings.Options)
		if err != nil {
			return nil, fmt.Errorf("volume type %s: %w", settings.Type, err)
		}
		volume.Driver = renderedType.Driver
		volume.DriverOpts = renderedType.Options
		composeProject.Volumes[volumeKey] = volume
		if renderedType.Provision != nil {
			volumeProvisions[volume.Name] = *renderedType.Provision
		}
	}

	// If the images of the bundle were copied, the image of the installer was
	// too.
	invocationImage := operation.Bundle.InvocationImages[0].Image
	relocatedImage, ok := operation.Relocation[invocationImage]
	if ok {
		invocationImage = relocatedImage
	}

	return &Project{
		Installation:     operation.Installation,
		Compose:          composeProject,
		ServiceLevels:    sortServicesByDependencies(composeProject.Services),
		StackVolumes:     stackVolumes,
		VolumeProvisions: volumeProvisions,
		InvocationImage:  invocationImage,
		Logins:           parameters.logins,
		ForceRecreate:    operation.Settings.ForceRecreate,
	}, nil
}

// buildVariables returns the environment variables of the compose document,
// with the values of the parameters. The variable of a parameter that was not
// given is empty, as docker compose does for a variable that is not set.
func (operation Operation) buildVariables() (types.Mapping, error) {
	variables := types.Mapping{}
	for parameterName, parameter := range operation.Bundle.Parameters {
		if parameter.Destination == nil || parameter.Destination.EnvironmentVariable == "" {
			continue
		}
		variableName := parameter.Destination.EnvironmentVariable
		variables[variableName] = ""
		value, ok := operation.Parameters[parameterName]
		if !ok {
			continue
		}
		text, err := cnab.FormatParameterValue(parameterName, value)
		if err != nil {
			return nil, err
		}
		variables[variableName] = text
	}
	return variables, nil
}
