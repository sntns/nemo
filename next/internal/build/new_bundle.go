package build

import (
	"path"

	"github.com/cnabio/cnab-go/bundle"
	"github.com/cnabio/cnab-go/bundle/definition"

	"github.com/sntns/nemo/next/pkg/cnab"
	"github.com/sntns/nemo/next/pkg/contract"
	"github.com/sntns/nemo/next/pkg/status"
)

// newBundle returns a bundle with its metadata and what every bundle built by
// nemo has: the parameters, the credential, the actions and the output of gill.
func newBundle(bundleMetadata metadata) bundle.Bundle {
	isSecret := true
	return bundle.Bundle{
		SchemaVersion: bundle.GetDefaultSchemaVersion(),
		Name:          bundleMetadata.Name,
		Version:       bundleMetadata.Version,
		Description:   bundleMetadata.Description,
		License:       bundleMetadata.License,
		Keywords:      bundleMetadata.Keywords,
		Maintainers:   bundleMetadata.Maintainers,
		Definitions: definition.Definitions{
			contract.ParameterOrchestrator: {Type: "string"},
			contract.ParameterNetworks:     {Type: "object"},
			contract.ParameterVolumes:      {Type: "object"},
			contract.ParameterVolumeTypes:  {Type: "object"},
			contract.ParameterRegistryAuth: {
				Type:      "string",
				WriteOnly: &isSecret,
			},
			contract.ParameterOverride: {Type: "string"},
			contract.ParameterTimeout: {
				Type:    "string",
				Default: "5m",
			},
			formatOutputDefinitionName(status.Output): {
				Type:             "string",
				ContentMediaType: "application/json",
			},
		},
		Parameters: map[string]bundle.Parameter{
			contract.ParameterOrchestrator: {
				Definition:  contract.ParameterOrchestrator,
				Description: "The orchestrator of the target: compose or swarm",
				Destination: &bundle.Location{EnvironmentVariable: "NEMO_ORCHESTRATOR"},
				Required:    true,
			},
			contract.ParameterNetworks: {
				Definition:  contract.ParameterNetworks,
				Description: "The names of the shared networks of the stack, as a JSON object by key",
				Destination: &bundle.Location{EnvironmentVariable: "NEMO_NETWORKS"},
			},
			contract.ParameterVolumes: {
				Definition:  contract.ParameterVolumes,
				Description: "The shared volumes of the stack, as a JSON object by name",
				Destination: &bundle.Location{EnvironmentVariable: "NEMO_VOLUMES"},
			},
			contract.ParameterVolumeTypes: {
				Definition:  contract.ParameterVolumeTypes,
				Description: "The volume types of the target, as a JSON object by name",
				Destination: &bundle.Location{EnvironmentVariable: "NEMO_VOLUME_TYPES"},
			},
			contract.ParameterRegistryAuth: {
				Definition:  contract.ParameterRegistryAuth,
				Description: "The logins used to pull the images, as a JSON object by registry",
				Destination: &bundle.Location{EnvironmentVariable: "NEMO_REGISTRY_AUTH"},
				ApplyTo:     []string{cnab.ActionInstall, cnab.ActionUpgrade},
			},
			contract.ParameterOverride: {
				Definition:  contract.ParameterOverride,
				Description: "The compose document to merge into the one of the bundle, as YAML",
				Destination: &bundle.Location{EnvironmentVariable: "NEMO_OVERRIDE"},
			},
			contract.ParameterTimeout: {
				Definition:  contract.ParameterTimeout,
				Description: "The maximum duration of an action, such as 5m or 90s",
				Destination: &bundle.Location{EnvironmentVariable: "NEMO_TIMEOUT"},
			},
		},
		Credentials: map[string]bundle.Credential{
			contract.CredentialOverride: {
				Location:    bundle.Location{EnvironmentVariable: "NEMO_CREDENTIALS"},
				Description: "The secrets used by the override, as a JSON object by variable",
				ApplyTo:     []string{cnab.ActionInstall, cnab.ActionUpgrade},
			},
		},
		Actions: map[string]bundle.Action{
			status.Action: {
				Description: "Get the status of the services",
			},
			cnab.ActionValidate: {
				Description: "Check that the target can run the bundle, without changing anything",
				Stateless:   true,
			},
		},
		Outputs: map[string]bundle.Output{
			status.Output: {
				Definition:  formatOutputDefinitionName(status.Output),
				Description: "The status of the services",
				ApplyTo:     []string{status.Action},
				Path:        path.Join(cnab.OutputsDirectory, status.Output),
			},
		},
		Custom: map[string]any{
			contract.VersionKey: contract.Version,
		},
	}
}
