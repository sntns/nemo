package load

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/compose-spec/compose-go/v2/loader"
	"github.com/compose-spec/compose-go/v2/types"
	"go.yaml.in/yaml/v3"

	"github.com/sntns/nemo/next/internal/composefile"
	"github.com/sntns/nemo/next/internal/decode"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/labels"
	"github.com/sntns/nemo/next/pkg/target"
)

// unresolvedMark is around the name of a variable, in the place of the value that is
// not known.
const unresolvedMark = "\uFFFC"

// ComposeRenderer reads the compose document of a bundle that nemo built. nemo
// creates its networks, and its volumes that have a name or that the manifest lists:
// the stack shares them. gill, which reads the whole document, creates the rest.
type ComposeRenderer struct{}

var _ Renderer = ComposeRenderer{}

// composeDocument is one of the compose documents that are merged.
type composeDocument struct {
	name       string
	root       *yaml.Node
	isOverride bool
}

// Render merges the compose documents of the bundle and its override, and returns
// what they deploy.
func (ComposeRenderer) Render(request RenderRequest) (BundleResources, error) {
	if !request.Bundle.IsBuiltByNemo() || request.Bundle.Document.Compose == nil {
		return BundleResources{}, nil
	}

	var documents []composeDocument
	for _, file := range request.Bundle.Document.Compose.Documents {
		root, err := composefile.ParseMap(file.Config)
		if err != nil {
			return BundleResources{}, fmt.Errorf("the compose document of the bundle: %s: %w", file.Name, err)
		}
		documents = append(documents, composeDocument{name: file.Name, root: root})
	}
	overrideRoot, err := composefile.Parse([]byte(request.Bundle.Override))
	if err != nil {
		return BundleResources{}, fmt.Errorf("the compose document of the bundle: %w", err)
	}
	if overrideRoot != nil {
		documents = append(documents, composeDocument{name: "override", root: overrideRoot, isOverride: true})
	}

	hasUnknownReplicas := map[string]bool{}
	var configFiles []types.ConfigFile
	for _, document := range documents {
		content, err := yaml.Marshal(request.keepSharedSections(document, hasUnknownReplicas))
		if err != nil {
			return BundleResources{}, fmt.Errorf("the compose document of the bundle: %w", err)
		}
		configFiles = append(configFiles, types.ConfigFile{Filename: document.name, Content: content})
	}
	project, err := loader.LoadWithContext(context.Background(), types.ConfigDetails{ConfigFiles: configFiles}, func(options *loader.Options) {
		options.SetProjectName(request.StackName, true)
		options.SkipInclude = true
		options.SkipResolveEnvironment = true
		options.Interpolate.LookupValue = func(variable string) (string, bool) {
			value, isKnown := request.LookupVariable(variable)
			if !isKnown {
				return unresolvedMark + variable + unresolvedMark, true
			}
			return value, true
		}
	})
	if err != nil {
		return BundleResources{}, fmt.Errorf("the compose document of the bundle: %w", err)
	}

	resources := BundleResources{
		ServiceNames: project.ServiceNames(),
		Services:     map[string]ServiceReplicas{},
	}
	for serviceName, service := range project.Services {
		isOnEveryNode := service.Deploy != nil && strings.HasPrefix(service.Deploy.Mode, "global")
		resources.Services[serviceName] = ServiceReplicas{
			Replicas:  service.GetScale(),
			IsMinimum: isOnEveryNode || hasUnknownReplicas[serviceName],
		}
	}
	if err := request.renderNetworks(&resources, project.Networks); err != nil {
		return BundleResources{}, err
	}
	if err := request.renderVolumes(&resources, project.Volumes); err != nil {
		return BundleResources{}, err
	}
	return resources, nil
}

// renderNetworks adds the networks that nemo creates for the bundle.
func (request RenderRequest) renderNetworks(resources *BundleResources, networks types.Networks) error {
	resources.NetworkKeys = slices.Sorted(maps.Keys(networks))
	for _, key := range resources.NetworkKeys {
		declaredNetwork := networks[key]
		hasDeclaredName, err := request.Bundle.Document.Compose.HasDeclaredName("networks", key, request.Bundle.Override)
		if err != nil {
			return err
		}
		// What the manifest does not say of a network is what the bundle says.
		manifestNetwork, isListed := request.Networks[key]
		if isListed {
			declaredNetwork = mergeManifestNetwork(request.StackName, key, declaredNetwork, hasDeclaredName, manifestNetwork)
		}
		if declaredNetwork.External {
			if manifestNetwork.External != nil {
				resources.HandedOverNetworks = append(resources.HandedOverNetworks, declaredNetwork.Name)
			}
			if manifestNetwork.HasSettings() {
				return errdefs.Errorf(errdefs.ErrInvalid, "network %s: the bundle declares it external, so the manifest can only give its name. For nemo to create it, add external: false to it in the manifest", key)
			}
			continue
		}
		// The bundles that declare no network share the default one.
		if key != "default" && !isListed && !hasDeclaredName {
			resources.UnnamedNetworks = append(resources.UnnamedNetworks, declaredNetwork.Name)
		}

		unresolvedVariables := listUnresolvedVariables(listNetworkTexts(declaredNetwork))
		if len(unresolvedVariables) > 0 {
			// An address that is not known cannot be read.
			declaredNetwork.Ipam = types.IPAMConfig{}
			resources.UnresolvedVariables = append(resources.UnresolvedVariables, unresolvedVariables...)
		}
		network, err := newNetwork(declaredNetwork)
		if err != nil {
			return fmt.Errorf("network %s: %w", key, err)
		}
		resources.Networks = append(resources.Networks, network)
		resources.InstallerSettings.StackNetworks = append(resources.InstallerSettings.StackNetworks, network.Name)
	}
	return nil
}

// renderVolumes adds the volumes that nemo creates for the bundle: those that the
// manifest lists, and those that the bundle names. gill finds the
// same volumes in Operation.newProject, in pkg/installer/project.go.
func (request RenderRequest) renderVolumes(resources *BundleResources, volumes types.Volumes) error {
	resources.VolumeKeys = slices.Sorted(maps.Keys(volumes))
	for _, key := range resources.VolumeKeys {
		declaredVolume := volumes[key]
		hasDeclaredName, err := request.Bundle.Document.Compose.HasDeclaredName("volumes", key, request.Bundle.Override)
		if err != nil {
			return err
		}
		// What the manifest does not say of a volume is what the bundle says.
		manifestVolume, isListed := request.Volumes[key]
		if isListed {
			if manifestVolume.External != nil {
				// As for compose, the default name of an external volume is its key.
				if !hasDeclaredName && *manifestVolume.External && declaredVolume.Name == request.StackName+"_"+key {
					declaredVolume.Name = key
				} else if !hasDeclaredName && !*manifestVolume.External && declaredVolume.Name == key {
					declaredVolume.Name = request.StackName + "_" + key
				}
				declaredVolume.External = types.External(*manifestVolume.External)
			}
			if manifestVolume.Name != "" {
				declaredVolume.Name = manifestVolume.Name
			}
			// A driver comes with its options. Options alone are added to those of the
			// bundle. Both replace the type of the volume.
			if manifestVolume.Driver != "" {
				declaredVolume.Driver = manifestVolume.Driver
				declaredVolume.DriverOpts = manifestVolume.Options
				declaredVolume.Extensions = nil
			} else if len(manifestVolume.Options) > 0 {
				declaredVolume.DriverOpts = labels.Merge(declaredVolume.DriverOpts, manifestVolume.Options)
				declaredVolume.Extensions = nil
			}
			if len(manifestVolume.Labels) > 0 {
				declaredVolume.Labels = labels.Merge(declaredVolume.Labels, manifestVolume.Labels)
			}
		}
		if declaredVolume.External {
			if manifestVolume.External != nil {
				resources.HandedOverVolumes = append(resources.HandedOverVolumes, declaredVolume.Name)
			}
			if manifestVolume.HasSettings() {
				return errdefs.Errorf(errdefs.ErrInvalid, "volume %s: the bundle declares it external, so the manifest can only give its name. For nemo to create it, add external: false to it in the manifest", key)
			}
			continue
		}
		if !isListed && !hasDeclaredName {
			resources.UnnamedVolumes = append(resources.UnnamedVolumes, declaredVolume.Name)
			continue
		}
		volumeDriver, err := request.renderVolumeDriver(key, declaredVolume)
		if err != nil {
			return fmt.Errorf("volume %s: %w", key, err)
		}

		volume := target.Volume{
			Name:    declaredVolume.Name,
			Driver:  volumeDriver.Driver,
			Options: volumeDriver.Options,
			Labels:  declaredVolume.Labels,
		}
		volume.Hash = hashVolume(volume)
		resources.Volumes = append(resources.Volumes, volume)
		resources.InstallerSettings.StackVolumes = append(resources.InstallerSettings.StackVolumes, volume.Name)
		volumeTexts := []string{volume.Name, volume.Driver}
		volumeTexts = slices.AppendSeq(volumeTexts, maps.Values(volume.Options))
		volumeTexts = slices.AppendSeq(volumeTexts, maps.Values(volume.Labels))
		resources.UnresolvedVariables = append(resources.UnresolvedVariables, listUnresolvedVariables(volumeTexts)...)
	}
	return nil
}

// renderVolumeDriver returns the driver that the target creates a volume of this type with
// (x-nemo-volume), or the driver of the declaration if the volume has no type.
func (request RenderRequest) renderVolumeDriver(key string, declaredVolume types.VolumeConfig) (target.VolumeDriver, error) {
	extension, hasType := declaredVolume.Extensions["x-nemo-volume"]
	if !hasType {
		return target.VolumeDriver{Driver: declaredVolume.Driver, Options: declaredVolume.DriverOpts}, nil
	}
	var volumeClaim struct {
		Type    string   `json:"type"`
		Options []string `json:"options,omitempty"`
	}
	if err := decode.Strict(extension, &volumeClaim); err != nil {
		return target.VolumeDriver{}, err
	}
	if declaredVolume.Driver != "" || len(declaredVolume.DriverOpts) > 0 {
		return target.VolumeDriver{}, errdefs.Errorf(errdefs.ErrInvalid, "a volume with a type cannot have a driver: the target sets the driver of each type")
	}
	volumeType, isKnown := request.VolumeTypes[volumeClaim.Type]
	if !isKnown {
		return target.VolumeDriver{}, errdefs.Errorf(errdefs.ErrInvalid, "the target has no volume type %q", volumeClaim.Type)
	}
	renderedVolume, err := volumeType.Render(request.StackName, key, volumeClaim.Options)
	if err != nil {
		return target.VolumeDriver{}, err
	}
	return renderedVolume.VolumeDriver, nil
}

// hashVolume returns the hash of a declaration. It is in a label of the volume
// on the target: if these bytes change, every installed volume is refused. The empty
// hash field is one of these bytes: do not remove it.
func hashVolume(volume target.Volume) string {
	declaration, _ := json.Marshal(struct { //nolint:errcheck // it is data, which marshals
		Kind    string            `json:"kind"`
		Name    string            `json:"name"`
		Hash    string            `json:"hash"`
		Driver  string            `json:"driver,omitempty"`
		Options map[string]string `json:"options,omitempty"`
	}{
		Kind:    "volume",
		Name:    volume.Name,
		Hash:    "",
		Driver:  volume.Driver,
		Options: volume.Options,
	})
	hash := sha256.Sum256(declaration)
	return "sha256:" + hex.EncodeToString(hash[:])
}

// listUnresolvedVariables returns the variables that are in these texts, and
// whose value is not known.
func listUnresolvedVariables(texts []string) []string {
	var variables []string
	for _, text := range slices.Sorted(slices.Values(texts)) {
		for i, part := range strings.Split(text, unresolvedMark) {
			if i%2 == 1 { // what is between two marks
				variables = append(variables, part)
			}
		}
	}
	return variables
}
