package swarm

import (
	"fmt"
	"maps"
	"slices"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/api/types/swarm"
	"github.com/moby/moby/api/types/volume"
	"github.com/opencontainers/go-digest"

	"github.com/sntns/nemo/next/pkg/docker"
	"github.com/sntns/nemo/next/pkg/installer"
	"github.com/sntns/nemo/next/pkg/installer/swarm/convert"
	"github.com/sntns/nemo/next/pkg/labels"
)

// installationSpecs has the spec of every object that gill creates for the
// installation.
type installationSpecs struct {
	services map[string]*swarm.ServiceSpec
	networks []docker.NetworkSpec
	volumes  []*volume.Volume
	configs  []swarm.ConfigSpec
	secrets  []swarm.SecretSpec
	// configNamesWithoutHash and secretNamesWithoutHash have the names of the
	// configs and of the secrets whose content is missing. Such a name stops
	// before the hash of the content.
	configNamesWithoutHash map[string]bool
	secretNamesWithoutHash map[string]bool
}

func newInstallationSpecs(project *installer.Project) (installationSpecs, error) {
	composeProject := project.Compose
	namespace := convert.NewNamespace(composeProject.Name)
	installationLabels := convert.AddNamespaceLabel(namespace, labels.Merge(project.Labels(), map[string]string{
		labels.Orchestrator: Name,
	}))
	specs := installationSpecs{
		services:               map[string]*swarm.ServiceSpec{},
		configNamesWithoutHash: map[string]bool{},
		secretNamesWithoutHash: map[string]bool{},
	}

	configNames := map[string]string{}
	for _, configKey := range slices.Sorted(maps.Keys(composeProject.Configs)) {
		config := composeProject.Configs[configKey]
		configNames[configKey] = formatConfigName(project, config)
		if installer.IsContentMissing(types.FileObjectConfig(config)) {
			specs.configNamesWithoutHash[configNames[configKey]] = true
		}
		if config.External {
			continue
		}
		specs.configs = append(specs.configs, swarm.ConfigSpec{
			Annotations: swarm.Annotations{
				Name:   configNames[configKey],
				Labels: labels.Merge(config.Labels, installationLabels, map[string]string{labels.Config: configKey}),
			},
			Data: []byte(config.Content),
		})
	}

	secretNames := map[string]string{}
	for _, secretKey := range slices.Sorted(maps.Keys(composeProject.Secrets)) {
		secret := composeProject.Secrets[secretKey]
		secretNames[secretKey] = formatSecretName(project, secret)
		if installer.IsContentMissing(types.FileObjectConfig(secret)) {
			specs.secretNamesWithoutHash[secretNames[secretKey]] = true
		}
		if secret.External {
			continue
		}
		specs.secrets = append(specs.secrets, swarm.SecretSpec{
			Annotations: swarm.Annotations{
				Name:   secretNames[secretKey],
				Labels: labels.Merge(secret.Labels, installationLabels, map[string]string{labels.Secret: secretKey}),
			},
			Data: []byte(secret.Content),
		})
	}

	stackVolumeLabels := map[string]map[string]string{}
	for _, volumeKey := range slices.Sorted(maps.Keys(composeProject.Volumes)) {
		volumeConfig := composeProject.Volumes[volumeKey]
		if volumeConfig.External {
			continue
		}
		if project.StackVolumes[volumeKey] {
			stackVolumeLabels[volumeConfig.Name] = volumeConfig.Labels
			continue
		}
		specs.volumes = append(specs.volumes, convert.Volume(volumeConfig, installationLabels))
	}

	for _, networkKey := range slices.Sorted(maps.Keys(composeProject.Networks)) {
		networkConfig := composeProject.Networks[networkKey]
		if networkConfig.External {
			continue
		}
		networkSpec, err := convert.Network(networkConfig, installationLabels)
		if err != nil {
			return installationSpecs{}, fmt.Errorf("networks.%s: %w", networkKey, err)
		}
		networkSpec.Options.Labels[labels.Hash], err = convert.HashNetwork(networkConfig)
		if err != nil {
			return installationSpecs{}, fmt.Errorf("networks.%s: %w", networkKey, err)
		}
		specs.networks = append(specs.networks, networkSpec)
	}

	for serviceName, serviceConfig := range composeProject.Services {
		serviceSpec, err := convert.Service(namespace, composeProject, serviceConfig, configNames, secretNames, installationLabels)
		if err != nil {
			return installationSpecs{}, fmt.Errorf("services.%s: %w", serviceName, err)
		}

		// Swarm creates a volume again on each node where a task mounts it,
		// with the labels of the mount. A volume that nemo created for the
		// stack must have the label of the stack there too, and not that of
		// this installation.
		for i := range serviceSpec.TaskTemplate.ContainerSpec.Mounts {
			serviceMount := &serviceSpec.TaskTemplate.ContainerSpec.Mounts[i]
			volumeLabels, isStackVolume := stackVolumeLabels[serviceMount.Source]
			if serviceMount.Type == mount.TypeVolume && isStackVolume {
				serviceMount.VolumeOptions.Labels = convert.AddNamespaceLabel(namespace, labels.Merge(volumeLabels, map[string]string{labels.Stack: project.Stack}))
			}
		}

		serviceSpec.Labels[labels.Hash], err = convert.HashService(serviceSpec)
		if err != nil {
			return installationSpecs{}, fmt.Errorf("services.%s: %w", serviceName, err)
		}
		specs.services[serviceName] = serviceSpec
	}
	return specs, nil
}

// formatConfigName returns the name of a config on the target. Swarm cannot
// change a config, so its name has a hash of its content: a new content is a
// new config, and the services that use it restart. The hash also has the name
// of the installation, so that two installations of a stack never share a
// config. If the content is missing, the name stops before the hash.
func formatConfigName(project *installer.Project, config types.ConfigObjConfig) string {
	if config.External {
		return config.Name
	}
	if installer.IsContentMissing(types.FileObjectConfig(config)) {
		return config.Name + "-"
	}
	contentHash := digest.FromString(project.Name + "\x00" + config.Content).Encoded()
	return config.Name + "-" + contentHash[:14]
}

// formatSecretName returns the name of a secret on the target. Swarm cannot
// change a secret, so its name has a hash of its content: a new content is a
// new secret, and the services that use it restart. The hash also has the name
// of the installation, so that two installations of a stack never share a
// secret. If the content is missing, the name stops before the hash.
func formatSecretName(project *installer.Project, secret types.SecretConfig) string {
	if secret.External {
		return secret.Name
	}
	if installer.IsContentMissing(types.FileObjectConfig(secret)) {
		return secret.Name + "-"
	}
	contentHash := digest.FromString(project.Name + "\x00" + secret.Content).Encoded()
	return secret.Name + "-" + contentHash[:14]
}

func isJob(serviceSpec *swarm.ServiceSpec) bool {
	return serviceSpec.Mode.ReplicatedJob != nil || serviceSpec.Mode.GlobalJob != nil
}

// formatServiceResource returns the name of a service in an event: service:api,
// or job:migrate.
func formatServiceResource(serviceSpec *swarm.ServiceSpec) string {
	if isJob(serviceSpec) {
		return "job:" + serviceSpec.Labels[labels.Service]
	}
	return "service:" + serviceSpec.Labels[labels.Service]
}

// formatServiceName returns the name of a service in an error: service api, or
// job migrate.
func formatServiceName(serviceSpec *swarm.ServiceSpec) string {
	if isJob(serviceSpec) {
		return "job " + serviceSpec.Labels[labels.Service]
	}
	return "service " + serviceSpec.Labels[labels.Service]
}
