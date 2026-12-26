// Package convert turns a compose project into what Swarm creates: the spec of
// each service, the networks and the volumes, as docker stack deploy does. It only
// computes. Its caller creates them.
//
// gill updates a service if the hash of its spec changes. What this package
// returns for a project must therefore stay the same, an empty list or a missing
// one included, or every installed service restarts.
package convert

import (
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/swarm"

	"github.com/sntns/nemo/next/pkg/docker"
	"github.com/sntns/nemo/next/pkg/labels"
)

// Service converts a compose service. configNames and secretNames have the name of
// each config and secret on the Swarm, by its key in the compose document.
//
// The spec does not have the label of its hash. The caller adds it with HashService,
// once the spec has its last change.
func Service(namespace Namespace, project *types.Project, serviceConfig types.ServiceConfig, configNames, secretNames, installationLabels map[string]string) (*swarm.ServiceSpec, error) {
	deploy := serviceConfig.Deploy
	if deploy == nil {
		deploy = &types.DeployConfig{}
	}

	// Mode
	mode, err := convertMode(serviceConfig, deploy)
	if err != nil {
		return nil, err
	}

	// Update and rollback. Swarm refuses them for a job, because it runs a job
	// again instead of updating it: a job gets no default ones.
	isJob := mode.ReplicatedJob != nil || mode.GlobalJob != nil
	var updateConfig *swarm.UpdateConfig
	if deploy.UpdateConfig != nil || !isJob {
		updateConfig = convertUpdateConfig(deploy.UpdateConfig)
	}
	var rollbackConfig *swarm.UpdateConfig
	if deploy.RollbackConfig != nil || !isJob {
		rollbackConfig = convertUpdateConfig(deploy.RollbackConfig)
	}

	// Placement
	placement := &swarm.Placement{
		Constraints: deploy.Placement.Constraints,
		MaxReplicas: deploy.Placement.MaxReplicas,
	}
	for _, preference := range deploy.Placement.Preferences {
		placement.Preferences = append(placement.Preferences, swarm.PlacementPreference{
			Spread: &swarm.SpreadOver{SpreadDescriptor: preference.Spread},
		})
	}
	if serviceConfig.Platform != "" {
		platformParts := strings.Split(serviceConfig.Platform, "/")
		if len(platformParts) < 2 {
			return nil, fmt.Errorf("platform %q: expected os/architecture", serviceConfig.Platform)
		}
		// Swarm knows no variant of an architecture.
		placement.Platforms = []swarm.Platform{
			{
				OS:           platformParts[0],
				Architecture: platformParts[1],
			},
		}
	}

	// DNS
	var dnsConfig *swarm.DNSConfig
	if len(serviceConfig.DNS) > 0 || len(serviceConfig.DNSSearch) > 0 || len(serviceConfig.DNSOpts) > 0 {
		dnsConfig = &swarm.DNSConfig{
			Search:  serviceConfig.DNSSearch,
			Options: serviceConfig.DNSOpts,
		}
	}
	for _, dnsServer := range serviceConfig.DNS {
		address, err := netip.ParseAddr(dnsServer)
		if err != nil {
			return nil, fmt.Errorf("dns: %w", err)
		}
		dnsConfig.Nameservers = append(dnsConfig.Nameservers, address)
	}

	// Volumes, networks, configs, secrets and ports
	mounts, err := convertMounts(serviceConfig, project.Volumes, installationLabels)
	if err != nil {
		return nil, err
	}
	networks, err := convertNetworks(serviceConfig, project.Networks)
	if err != nil {
		return nil, err
	}
	configReferences, err := convertConfigs(serviceConfig, configNames)
	if err != nil {
		return nil, err
	}
	secretReferences, err := convertSecrets(serviceConfig, secretNames)
	if err != nil {
		return nil, err
	}
	endpointSpec, err := convertPorts(serviceConfig, deploy)
	if err != nil {
		return nil, err
	}

	// Extra hosts, written as in /etc/hosts: IP host
	var extraHosts []string
	for hostName, addresses := range serviceConfig.ExtraHosts {
		for _, address := range addresses {
			extraHosts = append(extraHosts, address+" "+hostName)
		}
	}
	slices.Sort(extraHosts)

	// Isolation
	isolation := container.IsolationDefault
	if serviceConfig.Isolation != "" {
		isolation = container.Isolation(serviceConfig.Isolation)
	}

	// Restart policy
	var restartPolicy *swarm.RestartPolicy
	if deploy.RestartPolicy != nil {
		restartPolicy = &swarm.RestartPolicy{
			Condition:   swarm.RestartPolicyCondition(deploy.RestartPolicy.Condition),
			Delay:       (*time.Duration)(deploy.RestartPolicy.Delay),
			MaxAttempts: deploy.RestartPolicy.MaxAttempts,
			Window:      (*time.Duration)(deploy.RestartPolicy.Window),
		}
	}

	// Logs
	var logDriver *swarm.Driver
	if serviceConfig.Logging != nil {
		logDriver = &swarm.Driver{
			Name:    serviceConfig.Logging.Driver,
			Options: serviceConfig.Logging.Options,
		}
	}

	// As with docker stack deploy, deploy.labels are those of the service, and
	// labels are those of its containers.
	serviceLabel := map[string]string{labels.Service: serviceConfig.Name}
	return &swarm.ServiceSpec{
		Annotations: swarm.Annotations{
			Name:   namespace.FormatServiceName(serviceConfig.Name),
			Labels: labels.Merge(deploy.Labels, installationLabels, serviceLabel),
		},
		Mode:           mode,
		UpdateConfig:   updateConfig,
		RollbackConfig: rollbackConfig,
		EndpointSpec:   endpointSpec,
		TaskTemplate: swarm.TaskSpec{
			ContainerSpec: &swarm.ContainerSpec{
				Image:           serviceConfig.Image,
				Command:         serviceConfig.Entrypoint,
				Args:            serviceConfig.Command,
				Hostname:        serviceConfig.Hostname,
				Env:             docker.Environment(serviceConfig.Environment),
				Labels:          labels.Merge(serviceConfig.Labels, installationLabels, serviceLabel),
				Dir:             serviceConfig.WorkingDir,
				User:            serviceConfig.User,
				Groups:          serviceConfig.GroupAdd,
				StopGracePeriod: (*time.Duration)(serviceConfig.StopGracePeriod),
				StopSignal:      serviceConfig.StopSignal,
				TTY:             serviceConfig.Tty,
				OpenStdin:       serviceConfig.StdinOpen,
				ReadOnly:        serviceConfig.ReadOnly,
				Isolation:       isolation,
				Init:            serviceConfig.Init,
				Sysctls:         serviceConfig.Sysctls,
				CapabilityAdd:   serviceConfig.CapAdd,
				CapabilityDrop:  serviceConfig.CapDrop,
				Hosts:           extraHosts,
				DNSConfig:       dnsConfig,
				Ulimits:         docker.Ulimits(serviceConfig.Ulimits),
				Healthcheck:     docker.Healthcheck(serviceConfig.HealthCheck),
				Mounts:          mounts,
				Configs:         configReferences,
				Secrets:         secretReferences,
			},
			Resources:     convertResources(deploy.Resources),
			RestartPolicy: restartPolicy,
			Placement:     placement,
			Networks:      networks,
			LogDriver:     logDriver,
		},
	}, nil
}
