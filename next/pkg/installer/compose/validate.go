package compose

import (
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/compose-spec/compose-go/v2/types"

	"github.com/sntns/nemo/next/pkg/installer"
)

const unsupported = "not supported by Compose"

// Validate returns an error that lists what Compose cannot do in the project.
func (d *Deployer) Validate(project *installer.Project) error {
	return Validate(project)
}

// Validate returns an error that lists what Compose cannot do in the project. It needs no
// connection, so nemo also calls it, before it runs an installer.
func Validate(project *installer.Project) error {
	if err := project.Validate(); err != nil {
		return err
	}
	if err := validateProject(project.Compose).Err(); err != nil {
		return err
	}
	specs, err := newInstallationSpecs(project)
	if err != nil {
		return err
	}
	return validateFiles(specs).Err()
}

// validateFiles returns an error for each config or secret that Docker cannot copy
// into the container of its service, because the container is read-only.
func validateFiles(specs installationSpecs) installer.Problems {
	problems := installer.NewProblems()
	for _, serviceName := range slices.Sorted(maps.Keys(specs.services)) {
		serviceSpec := specs.services[serviceName]
		if !serviceSpec.Host.ReadonlyRootfs {
			continue
		}
		for _, file := range serviceSpec.Files {
			_, isWritable := findWritableVolume(serviceSpec.Host.Mounts, file.Path)
			problems.WithPath("services", serviceName, "read_only").AddErrorIf(
				!isWritable,
				"a config or a secret cannot be copied to "+file.Path+" in a read-only container: remove read_only, or give a target in a writable volume",
			)
		}
	}
	return problems
}

// validateProject returns what Compose cannot do in the project as errors, and
// what it ignores as warnings. It ignores the settings that only Swarm has,
// because a bundle may have them to run on both.
func validateProject(project *types.Project) installer.Problems {
	problems := installer.NewProblems()
	validateServices(problems, project)
	validateConfigs(problems, project)
	validateSecrets(problems, project)
	return problems
}

func validateServices(problems installer.Problems, project *types.Project) {
	for _, serviceName := range slices.Sorted(maps.Keys(project.Services)) {
		serviceConfig := project.Services[serviceName]
		serviceProblems := problems.WithPath("services", serviceName)

		validateServiceOptions(serviceProblems, serviceConfig)
		validateSecurityOptions(serviceProblems, serviceConfig)
		validateSharedContainers(serviceProblems, project, serviceConfig)
		validateVolumes(serviceProblems, project, serviceConfig)
		validateServiceNetworks(serviceProblems, serviceConfig)
		validatePorts(serviceProblems, serviceConfig)
		validateDeploy(serviceProblems, serviceConfig)
	}
}

func validateServiceOptions(problems installer.Problems, serviceConfig types.ServiceConfig) {
	problems.WithPath("container_name").AddErrorIf(
		serviceConfig.ContainerName != "",
		"not supported: nemo names containers <stack>-<service>-<n>",
	)

	problems.WithPath("links").AddErrorIf(
		len(serviceConfig.Links) > 0,
		"not supported: legacy links, use networks",
	)

	problems.WithPath("external_links").AddErrorIf(
		len(serviceConfig.ExternalLinks) > 0,
		"not supported: use networks",
	)

	problems.WithPath("net").AddErrorIf(serviceConfig.Net != "", "not supported: use networks")
	problems.WithPath("blkio_config").AddErrorIf(serviceConfig.BlkioConfig != nil, unsupported)

	problems.WithPath("cpu_count").AddErrorIf(serviceConfig.CPUCount != 0, unsupported)
	problems.WithPath("cpu_percent").AddErrorIf(serviceConfig.CPUPercent != 0, unsupported)
	problems.WithPath("cpu_rt_period").AddErrorIf(serviceConfig.CPURTPeriod != 0, unsupported)
	problems.WithPath("cpu_rt_runtime").AddErrorIf(serviceConfig.CPURTRuntime != 0, unsupported)

	problems.WithPath("credential_spec").AddErrorIf(serviceConfig.CredentialSpec != nil, unsupported)
	problems.WithPath("gpus").AddErrorIf(len(serviceConfig.Gpus) > 0, unsupported)

	problems.WithPath("mac_address").AddErrorIf(
		serviceConfig.MacAddress != "",
		"not supported: use networks.<network>.mac_address",
	)

	problems.WithPath("pull_refresh_after").AddErrorIf(serviceConfig.PullRefreshAfter != "", unsupported)

	problems.WithPath("pull_policy").AddErrorIf(
		serviceConfig.PullPolicy != "" &&
			!slices.Contains([]string{
				types.PullPolicyAlways,
				types.PullPolicyMissing,
				types.PullPolicyIfNotPresent,
				types.PullPolicyNever,
			}, serviceConfig.PullPolicy),
		unsupported,
	)

	problems.WithPath("use_api_socket").AddErrorIf(serviceConfig.UseAPISocket, unsupported)

	problems.WithPath("healthcheck.start_interval").AddErrorIf(
		serviceConfig.HealthCheck != nil && serviceConfig.HealthCheck.StartInterval != nil,
		unsupported,
	)

	problems.WithPath("uts").AddErrorIf(
		!slices.Contains([]string{"", "host"}, serviceConfig.Uts),
		"not supported by Compose: only host is supported",
	)

	problems.WithPath("cgroup").AddErrorIf(
		!slices.Contains([]string{"", "host", "private"}, serviceConfig.Cgroup),
		"not supported by Compose: only host and private are supported",
	)

	problems.WithPath("log_driver").AddErrorIf(
		serviceConfig.LogDriver != "",
		"not supported: use logging",
	)

	problems.WithPath("log_opt").AddErrorIf(
		len(serviceConfig.LogOpt) > 0,
		"not supported: use logging",
	)
}

func validateSecurityOptions(problems installer.Problems, serviceConfig types.ServiceConfig) {
	securityProblems := problems.WithPath("security_opt")
	for _, securityOption := range serviceConfig.SecurityOpt {
		// An option is written NAME=VALUE, or NAME:VALUE as before.
		optionName, optionValue, hasValue := strings.Cut(securityOption, "=")
		if !hasValue {
			optionName, optionValue, hasValue = strings.Cut(securityOption, ":")
		}

		securityProblems.AddErrorIf(
			!hasValue && securityOption != "no-new-privileges",
			securityOption+" is invalid: expected NAME=VALUE",
		)

		securityProblems.AddErrorIf(
			hasValue && optionName == "seccomp" &&
				!slices.Contains([]string{"builtin", "unconfined"}, optionValue),
			securityOption+" is not supported: a bundle cannot use a file of the host, use seccomp=builtin or seccomp=unconfined",
		)
	}
}

// validateSharedContainers checks that a service whose namespaces or volumes another
// one uses has a container.
func validateSharedContainers(problems installer.Problems, project *types.Project, serviceConfig types.ServiceConfig) {
	sharedServices := map[string]string{ // by the key of the compose document
		"network_mode": serviceConfig.NetworkMode,
		"ipc":          serviceConfig.Ipc,
		"pid":          serviceConfig.Pid,
	}
	for _, key := range slices.Sorted(maps.Keys(sharedServices)) {
		sharedName, isService := strings.CutPrefix(sharedServices[key], "service:")
		sharedService := project.Services[sharedName]
		problems.WithPath(key).AddErrorIf(
			isService && sharedService.GetScale() == 0,
			"service "+sharedName+" has no replica: its first container is needed",
		)
	}

	for _, volumesFrom := range serviceConfig.VolumesFrom {
		if strings.HasPrefix(volumesFrom, "container:") {
			continue
		}
		sharedName, _, _ := strings.Cut(volumesFrom, ":")
		sharedService := project.Services[sharedName]
		problems.WithPath("volumes_from").AddErrorIf(
			sharedService.GetScale() == 0,
			"service "+sharedName+" has no replica: its first container is needed",
		)
	}
}

func validateVolumes(problems installer.Problems, project *types.Project, serviceConfig types.ServiceConfig) {
	for i, volume := range serviceConfig.Volumes {
		volumeKey := fmt.Sprintf("volumes[%d]", i)

		problems.WithPath(volumeKey, "type").AddErrorIf(
			volume.Type == types.VolumeTypeImage ||
				volume.Type == types.VolumeTypeCluster,
			unsupported,
		)

		// It is a path of the host, and not of the system where the check runs: nemo may run on
		// Windows.
		problems.WithPath(volumeKey, "source").AddErrorIf(
			volume.Type == types.VolumeTypeBind &&
				(!path.IsAbs(volume.Source) ||
					strings.HasPrefix(volume.Source, project.WorkingDir+"/") ||
					volume.Source == project.WorkingDir),
			"a bind mount needs an absolute path on the host",
		)

		problems.WithPath(volumeKey, "bind").AddErrorIf(
			volume.Bind != nil &&
				(volume.Bind.SELinux != "" || volume.Bind.Recursive != ""),
			"selinux and recursive are not supported by Compose",
		)
	}
}

func validateServiceNetworks(problems installer.Problems, serviceConfig types.ServiceConfig) {
	for _, networkKey := range slices.Sorted(maps.Keys(serviceConfig.Networks)) {
		serviceNetwork := serviceConfig.Networks[networkKey]

		problems.WithPath("networks", networkKey).AddErrorIf(
			serviceNetwork != nil &&
				(len(serviceNetwork.LinkLocalIPs) > 0 || serviceNetwork.InterfaceName != ""),
			"link_local_ips and interface_name are not supported by Compose",
		)
	}
}

func validatePorts(problems installer.Problems, serviceConfig types.ServiceConfig) {
	for i, port := range serviceConfig.Ports {
		problems.WithPath(fmt.Sprintf("ports[%d].app_protocol", i)).AddErrorIf(
			port.AppProtocol != "",
			unsupported,
		)
	}
}

func validateDeploy(problems installer.Problems, serviceConfig types.ServiceConfig) {
	if serviceConfig.Deploy == nil {
		return
	}

	deployConfig := serviceConfig.Deploy
	deployProblems := problems.WithPath("deploy")

	deployProblems.WithPath("mode").AddErrorIf(
		!slices.Contains([]string{"", "replicated", "replicated-job"}, deployConfig.Mode),
		"only replicated and replicated-job are supported by Compose",
	)

	deployProblems.WithPath("labels").AddWarningIf(
		len(deployConfig.Labels) > 0,
		"ignored: Compose has no service object to label, use labels",
	)

	deployProblems.WithPath("placement").AddWarningIf(
		len(deployConfig.Placement.Constraints)+len(deployConfig.Placement.Preferences) > 0 ||
			deployConfig.Placement.MaxReplicas != 0,
		"ignored: Compose runs on one host",
	)

	deployProblems.WithPath("update_config").AddWarningIf(
		deployConfig.UpdateConfig != nil,
		"ignored: Compose recreates changed containers",
	)

	deployProblems.WithPath("rollback_config").AddWarningIf(
		deployConfig.RollbackConfig != nil,
		"ignored: Compose recreates changed containers",
	)

	deployProblems.WithPath("endpoint_mode").AddWarningIf(
		deployConfig.EndpointMode != "",
		"ignored: with Compose, containers connect to each other by name",
	)

	deployProblems.WithPath("restart_policy").AddWarningIf(
		deployConfig.RestartPolicy != nil &&
			(deployConfig.RestartPolicy.Delay != nil || deployConfig.RestartPolicy.Window != nil),
		"delay and window are ignored: the daemon restarts containers itself",
	)

	for _, resource := range []*types.Resource{
		deployConfig.Resources.Limits,
		deployConfig.Resources.Reservations,
	} {
		deployProblems.WithPath("resources").AddErrorIf(
			resource != nil &&
				(len(resource.Devices) > 0 || len(resource.GenericResources) > 0),
			"devices and generic resources are not supported by Compose",
		)
	}
}

func validateConfigs(problems installer.Problems, project *types.Project) {
	for _, configKey := range slices.Sorted(maps.Keys(project.Configs)) {
		config := project.Configs[configKey]
		configProblems := problems.WithPath("configs", configKey)

		configProblems.WithPath("external").AddErrorIf(
			bool(config.External),
			"not supported: configs are files copied into the containers",
		)

		configProblems.WithPath("driver").AddErrorIf(
			config.Driver != "" || config.TemplateDriver != "",
			unsupported,
		)
	}
}

func validateSecrets(problems installer.Problems, project *types.Project) {
	for _, secretKey := range slices.Sorted(maps.Keys(project.Secrets)) {
		secret := project.Secrets[secretKey]
		secretProblems := problems.WithPath("secrets", secretKey)

		secretProblems.WithPath("external").AddErrorIf(
			bool(secret.External),
			"not supported: secrets are files copied into the containers",
		)

		secretProblems.WithPath("driver").AddErrorIf(
			secret.Driver != "" || secret.TemplateDriver != "",
			unsupported,
		)
	}
}
