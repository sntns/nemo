// Package contract has what nemo and gill must agree on: what nemo gives to
// gill in addition to the inputs of CNAB, and the lines that gill prints for
// nemo. nemo and gill both import this package, and it imports neither.
package contract

import (
	"github.com/sntns/nemo/next/pkg/errdefs"
)

// Version is the version of the contract between this nemo and its gill. nemo
// refuses a bundle built with another version.
const Version = 2

// VersionEnv is the environment variable that gives Version to gill.
const VersionEnv = "NEMO_CONTRACT"

// Keys of the custom section of a bundle.json.
const (
	// VersionKey is the key of the Version that the bundle was built with.
	VersionKey = "io.nemo.contract"
	// ComposeKey is the key of the compose document.
	ComposeKey = "io.nemo.compose"
)

// These parameters are in every bundle that nemo builds. nemo sets them itself,
// and a manifest cannot.
const (
	// ParameterOrchestrator is the name of the orchestrator of the target.
	ParameterOrchestrator = "nemo-orchestrator"
	// ParameterNetworks is a JSON object with the networks whose name or external
	// is in the manifest: a Network by its key in the compose document.
	ParameterNetworks = "nemo-networks"
	// ParameterVolumes is a JSON object with the volumes of the stack: a
	// Volume by its name.
	ParameterVolumes = "nemo-volumes"
	// ParameterVolumeTypes is a JSON object with the volume types of the
	// target, which x-nemo-volume refers to: a VolumeType of pkg/target by its
	// name.
	ParameterVolumeTypes = "nemo-volume-types"
	// ParameterRegistryAuth is a JSON object with the logins that gill pulls
	// the images with: {username, password} or {identitytoken} by the registry.
	// It is a secret.
	ParameterRegistryAuth = "nemo-registry-auth"
	// ParameterOverride is the compose document of the installation, in YAML.
	// gill merges it into that of the bundle.
	ParameterOverride = "nemo-override"
)

// ReservedParameters has the parameters that nemo sets itself.
var ReservedParameters = []string{
	ParameterOrchestrator,
	ParameterNetworks,
	ParameterVolumes,
	ParameterVolumeTypes,
	ParameterRegistryAuth,
	ParameterOverride,
}

// CredentialOverride is a JSON object with the secrets that only the override
// uses: a text by its variable. nemo sets it itself, as it does for
// ReservedParameters.
const CredentialOverride = "nemo-credentials"

// ParameterTimeout is the time that an action may take, written as a duration
// of Go, such as 5m. It is in every bundle that nemo builds, and a manifest may
// set it.
const ParameterTimeout = "nemo-timeout"

// Network is a network of the stack, in ParameterNetworks. gill needs nothing more,
// because it does not create the network.
type Network struct {
	Name     string `json:"name,omitempty"`
	External *bool  `json:"external,omitempty"`
}

// Volume is a volume of the stack, in ParameterVolumes.
type Volume struct {
	Name     string            `json:"name,omitempty"`
	External *bool             `json:"external,omitempty"`
	Driver   string            `json:"driver,omitempty"`
	Options  map[string]string `json:"options,omitempty"`
	Labels   map[string]string `json:"labels,omitempty"`
}

// ParseBundleVersion returns the contract version of a bundle, read in the
// custom section of its bundle.json. It returns 0 if nemo did not build the
// bundle, and an error if the version is not Version.
func ParseBundleVersion(name string, custom map[string]any) (int, error) {
	bundleVersion, hasVersion := custom[VersionKey]
	if !hasVersion {
		_, hasCompose := custom[ComposeKey]
		if hasCompose {
			return 0, errdefs.Errorf(errdefs.ErrUnsupported, "%s was built with nemo 0.21: the bundle must be built again with this version of nemo", name)
		}
		return 0, nil
	}

	// The version is a float64 if the bundle.json was read as JSON, and an int
	// if nemo has just built the bundle.
	switch number := bundleVersion.(type) {
	case float64:
		if int(number) == Version {
			return Version, nil
		}
	case int:
		if number == Version {
			return Version, nil
		}
	}
	return 0, errdefs.Errorf(errdefs.ErrUnsupported, "%s uses version %v of the nemo contract, but this nemo uses version %d: the bundle must be built again with this version of nemo", name, bundleVersion, Version)
}
