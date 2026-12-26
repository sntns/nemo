package compose

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/volume"

	"github.com/sntns/nemo/next/pkg/docker"
	"github.com/sntns/nemo/next/pkg/installer"
	"github.com/sntns/nemo/next/pkg/installer/compose/convert"
	"github.com/sntns/nemo/next/pkg/labels"
)

// installationSpecs has the spec of every object that gill creates for the
// installation.
type installationSpecs struct {
	services map[string]*convert.ServiceSpec
	networks []docker.NetworkSpec
	volumes  []*volume.Volume
}

func newInstallationSpecs(project *installer.Project) (installationSpecs, error) {
	composeProject := project.Compose
	installationLabels := labels.Merge(project.Labels(), map[string]string{
		convert.ProjectLabel: composeProject.Name,
		labels.Orchestrator:  Name,
	})
	specs := installationSpecs{
		services: map[string]*convert.ServiceSpec{},
	}

	for _, volumeKey := range slices.Sorted(maps.Keys(composeProject.Volumes)) {
		volumeConfig := composeProject.Volumes[volumeKey]
		if bool(volumeConfig.External) || project.StackVolumes[volumeKey] {
			continue
		}
		specs.volumes = append(specs.volumes, convert.Volume(volumeKey, volumeConfig, installationLabels))
	}

	for _, networkKey := range slices.Sorted(maps.Keys(composeProject.Networks)) {
		networkConfig := composeProject.Networks[networkKey]
		if networkConfig.External {
			continue
		}
		networkSpec, err := convert.Network(networkKey, networkConfig, installationLabels)
		if err != nil {
			return installationSpecs{}, fmt.Errorf("networks.%s: %w", networkKey, err)
		}
		networkSpec.Options.Labels[labels.Hash], err = convert.HashNetwork(networkConfig)
		if err != nil {
			return installationSpecs{}, fmt.Errorf("networks.%s: %w", networkKey, err)
		}
		specs.networks = append(specs.networks, networkSpec)
	}

	conditions := convert.Conditions(composeProject)
	for serviceName, serviceConfig := range composeProject.Services {
		serviceSpec, err := convert.Service(composeProject, serviceConfig, installationLabels)
		if err != nil {
			return installationSpecs{}, fmt.Errorf("services.%s: %w", serviceName, err)
		}

		serviceSpec.Condition = conditions[serviceName]
		if installer.IsJob(serviceConfig) {
			serviceSpec.IsJob = true
			serviceSpec.Condition = convert.Completed
			// With the policies always and unless-stopped, Docker starts a job
			// again even after it has succeeded.
			if serviceSpec.Host.RestartPolicy.IsAlways() || serviceSpec.Host.RestartPolicy.IsUnlessStopped() {
				serviceSpec.Host.RestartPolicy = container.RestartPolicy{Name: container.RestartPolicyOnFailure}
			}
		}

		for _, configReference := range serviceConfig.Configs {
			config := composeProject.Configs[configReference.Source]
			if installer.IsContentMissing(types.FileObjectConfig(config)) {
				serviceSpec.HasMissingContent = true
			}
		}
		for _, secretReference := range serviceConfig.Secrets {
			secret := composeProject.Secrets[secretReference.Source]
			if installer.IsContentMissing(types.FileObjectConfig(secret)) {
				serviceSpec.HasMissingContent = true
			}
		}

		serviceSpec.Hash, err = convert.HashService(serviceSpec)
		if err != nil {
			return installationSpecs{}, fmt.Errorf("services.%s: %w", serviceName, err)
		}
		specs.services[serviceName] = serviceSpec
	}
	return specs, nil
}

// isCreatedFromSpec reports whether a container was created from the spec of its
// service. If some content is missing, it compares the declaration only.
func isCreatedFromSpec(serviceSpec *convert.ServiceSpec, existingContainer container.Summary) bool {
	containerHash := existingContainer.Labels[labels.Hash]
	if !serviceSpec.HasMissingContent {
		return containerHash == serviceSpec.Hash
	}
	containerDeclarationHash, _, _ := strings.Cut(containerHash, ".")
	declarationHash, _, _ := strings.Cut(serviceSpec.Hash, ".")
	return containerDeclarationHash == declarationHash
}

// findDetachedNetwork returns the name of a network of the service that a
// container is not on, or an empty string. If a network was created again under
// the same name, a container that was on the former one is not on it.
// networkIDs has the ID of each network of the target, by its name.
func findDetachedNetwork(serviceSpec *convert.ServiceSpec, existingContainer container.Summary, networkIDs map[string]string) string {
	if serviceSpec.Networking == nil {
		return ""
	}
	for _, networkName := range slices.Sorted(maps.Keys(serviceSpec.Networking.EndpointsConfig)) {
		if existingContainer.NetworkSettings == nil || existingContainer.NetworkSettings.Networks[networkName] == nil {
			return networkName
		}
		attachedNetworkID := existingContainer.NetworkSettings.Networks[networkName].NetworkID
		// Podman returns the name of the network instead of its ID.
		if attachedNetworkID != networkIDs[networkName] && attachedNetworkID != networkName && attachedNetworkID != "" {
			return networkName
		}
	}
	return ""
}

// formatServiceResource returns the name of a service in an event: service:api,
// or job:migrate.
func formatServiceResource(serviceName string, isJob bool) string {
	if isJob {
		return "job:" + serviceName
	}
	return "service:" + serviceName
}

// formatServiceName returns the name of a service in an error: service api, or
// job migrate.
func formatServiceName(serviceName string, isJob bool) string {
	if isJob {
		return "job " + serviceName
	}
	return "service " + serviceName
}
