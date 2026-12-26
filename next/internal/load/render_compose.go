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
	if err := renderNetworks(&resources, documents, project.Networks); err != nil {
		return BundleResources{}, err
	}
	if err := request.renderVolumes(&resources, documents, project.Volumes); err != nil {
		return BundleResources{}, err
	}
	return resources, nil
}

// renderNetworks adds the networks that nemo creates for the bundle.
func renderNetworks(resources *BundleResources, documents []composeDocument, networks types.Networks) error {
	for _, key := range slices.Sorted(maps.Keys(networks)) {
		declaredNetwork := networks[key]
		if declaredNetwork.External {
			continue
		}
		unsupportedKey := ""
		switch {
		case bool(declaredNetwork.Attachable):
			unsupportedKey = "attachable"
		case len(declaredNetwork.Labels) > 0:
			unsupportedKey = "labels"
		case declaredNetwork.Ipam.Driver != "" || len(declaredNetwork.Ipam.Config) > 0:
			unsupportedKey = "ipam"
		case declaredNetwork.EnableIPv4 != nil:
			unsupportedKey = "enable_ipv4"
		case declaredNetwork.EnableIPv6 != nil:
			unsupportedKey = "enable_ipv6"
		}
		if unsupportedKey != "" {
			err := errdefs.Errorf(errdefs.ErrNotImplemented, "%s is not supported yet for a network of the stack", unsupportedKey)
			return fmt.Errorf("network %s: %w", key, err)
		}
		// The bundles that declare no network share the default one.
		if key != "default" && !hasDeclaredName(documents, "networks", key) {
			resources.UnnamedNetworks = append(resources.UnnamedNetworks, declaredNetwork.Name)
		}

		network := target.Network{
			Name:     declaredNetwork.Name,
			Driver:   declaredNetwork.Driver,
			Internal: declaredNetwork.Internal,
			Options:  declaredNetwork.DriverOpts,
		}
		network.Hash = hashNetwork(network)
		resources.Networks = append(resources.Networks, network)
		resources.InstallerSettings.StackObjects = append(resources.InstallerSettings.StackObjects, network.Name)
		networkTexts := []string{network.Name, network.Driver}
		networkTexts = slices.AppendSeq(networkTexts, maps.Values(network.Options))
		resources.UnresolvedVariables = append(resources.UnresolvedVariables, listUnresolvedVariables(networkTexts)...)
	}
	return nil
}

// renderVolumes adds the volumes that nemo creates for the bundle: those that the
// manifest lists, and those that the bundle names. gill finds the
// same volumes in Operation.newProject, in pkg/installer/project.go.
func (request RenderRequest) renderVolumes(resources *BundleResources, documents []composeDocument, volumes types.Volumes) error {
	for _, key := range slices.Sorted(maps.Keys(volumes)) {
		declaredVolume := volumes[key]
		// What the manifest does not say of a volume is what the bundle says.
		manifestVolume, isListed := request.Volumes[key]
		if isListed {
			declaredVolume.External = types.External(manifestVolume.External)
			if manifestVolume.Name != "" {
				declaredVolume.Name = manifestVolume.Name
			}
			if manifestVolume.Driver != "" || len(manifestVolume.Options) > 0 {
				declaredVolume.Driver = manifestVolume.Driver
				declaredVolume.DriverOpts = manifestVolume.Options
				declaredVolume.Extensions = nil
			}
		}
		if declaredVolume.External {
			continue
		}
		if !isListed && !hasDeclaredName(documents, "volumes", key) {
			resources.UnnamedVolumes = append(resources.UnnamedVolumes, declaredVolume.Name)
			continue
		}
		if len(declaredVolume.Labels) > 0 {
			err := errdefs.Errorf(errdefs.ErrNotImplemented, "labels is not supported yet for a volume of the stack")
			return fmt.Errorf("volume %s: %w", key, err)
		}
		volumeDriver, err := request.renderVolumeDriver(key, declaredVolume)
		if err != nil {
			return fmt.Errorf("volume %s: %w", key, err)
		}

		volume := target.Volume{
			Name:    declaredVolume.Name,
			Driver:  volumeDriver.Driver,
			Options: volumeDriver.Options,
		}
		volume.Hash = hashVolume(volume)
		resources.Volumes = append(resources.Volumes, volume)
		resources.InstallerSettings.StackObjects = append(resources.InstallerSettings.StackObjects, volume.Name)
		volumeTexts := []string{volume.Name, volume.Driver}
		volumeTexts = slices.AppendSeq(volumeTexts, maps.Values(volume.Options))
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
	if renderedVolume.Provision != nil {
		return target.VolumeDriver{}, errdefs.Errorf(errdefs.ErrNotImplemented, "a volume type with provision is not supported yet for a volume shared by installations")
	}
	return renderedVolume.VolumeDriver, nil
}

// hashNetwork returns the hash of a declaration. It is in a label of the network
// on the target: if these bytes change, every installed network is recreated. The empty
// hash field is one of these bytes: do not remove it.
func hashNetwork(network target.Network) string {
	declaration, _ := json.Marshal(struct { //nolint:errcheck // it is data, which marshals
		Kind     string            `json:"kind"`
		Name     string            `json:"name"`
		Hash     string            `json:"hash"`
		Driver   string            `json:"driver,omitempty"`
		Internal bool              `json:"internal,omitempty"`
		Options  map[string]string `json:"options,omitempty"`
	}{
		Kind:     "network",
		Name:     network.Name,
		Hash:     "",
		Driver:   network.Driver,
		Internal: network.Internal,
		Options:  network.Options,
	})
	hash := sha256.Sum256(declaration)
	return "sha256:" + hex.EncodeToString(hash[:])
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

// hasDeclaredName returns true if one of these documents gives a name to that
// network or that volume.
func hasDeclaredName(documents []composeDocument, section, key string) bool {
	for _, document := range documents {
		name := composefile.FindValue(document.root, section, key, "name")
		if name != nil && name.Tag != "!!null" && name.Tag != "!reset" {
			return true
		}
	}
	return false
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
