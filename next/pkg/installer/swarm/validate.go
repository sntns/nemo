package swarm

import (
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/compose-spec/compose-go/v2/types"

	"github.com/sntns/nemo/next/pkg/installer"
	"github.com/sntns/nemo/next/pkg/installer/swarm/convert"
)

const (
	useResources           = "not supported by Swarm: use deploy.resources"
	useResourcesLimitsPids = "not supported by Swarm: use deploy.resources.limits.pids"
	useRestartPolicy       = "not supported by Swarm: use deploy.restart_policy"
	useLogging             = "not supported by Swarm: use logging"
	unsupported            = "not supported by Swarm"
)

// contentHashLength is the length of what gill adds to the name of a config or
// of a secret: a dash and 14 characters of the hash of its content.
const contentHashLength = 15

// Validate returns an error that lists what Swarm cannot do in the project.
func (d *Deployer) Validate(project *installer.Project) error {
	return Validate(project)
}

// Validate returns an error that lists what Swarm cannot do in the project. It needs no
// connection, so nemo also calls it, before it runs an installer.
func Validate(project *installer.Project) error {
	if err := project.Validate(); err != nil {
		return err
	}
	if err := validateProject(project.Compose).Err(); err != nil {
		return err
	}
	_, err := newInstallationSpecs(project)
	return err
}

// validateProject returns what Swarm cannot do in the project as errors, and
// what it ignores as warnings.
func validateProject(project *types.Project) installer.Problems {
	problems := installer.NewProblems()
	validateServices(problems, project)
	validateNetworks(problems, project)
	validateConfigs(problems, project)
	validateSecrets(problems, project)
	return problems
}

func validateServices(problems installer.Problems, project *types.Project) {
	for _, serviceName := range slices.Sorted(maps.Keys(project.Services)) {
		serviceConfig := project.Services[serviceName]
		serviceProblems := problems.WithPath("services", serviceName)

		validateServiceOptions(serviceProblems, serviceConfig)
		validatePorts(serviceProblems, serviceConfig)
		validateVolumes(serviceProblems, project, serviceConfig)
		validateServiceNetworks(serviceProblems, serviceConfig)
		validateDeploy(serviceProblems, serviceConfig)
		validateServiceName(serviceProblems, project, serviceName)
	}
}

func validateServiceOptions(problems installer.Problems, serviceConfig types.ServiceConfig) {
	// compose-go sets restart from deploy.restart_policy, which Swarm supports.
	problems.WithPath("restart").AddErrorIf(
		serviceConfig.Restart != "" && (serviceConfig.Deploy == nil || serviceConfig.Deploy.RestartPolicy == nil),
		useRestartPolicy,
	)

	problems.WithPath("container_name").AddErrorIf(
		serviceConfig.ContainerName != "",
		"not supported by Swarm: tasks are named by Swarm",
	)

	problems.WithPath("links").AddErrorIf(len(serviceConfig.Links) > 0, unsupported)
	problems.WithPath("external_links").AddErrorIf(len(serviceConfig.ExternalLinks) > 0, unsupported)

	problems.WithPath("network_mode").AddErrorIf(
		serviceConfig.Net != "" || serviceConfig.NetworkMode != "",
		unsupported,
	)

	problems.WithPath("annotations").AddErrorIf(len(serviceConfig.Annotations) > 0, unsupported)
	problems.WithPath("blkio_config").AddErrorIf(serviceConfig.BlkioConfig != nil, unsupported)
	problems.WithPath("cgroup_parent").AddErrorIf(serviceConfig.CgroupParent != "", unsupported)
	problems.WithPath("cgroup").AddErrorIf(serviceConfig.Cgroup != "", unsupported)

	problems.WithPath("cpu_count").AddErrorIf(serviceConfig.CPUCount != 0, unsupported)
	problems.WithPath("cpu_percent").AddErrorIf(serviceConfig.CPUPercent != 0, unsupported)
	problems.WithPath("cpu_period").AddErrorIf(serviceConfig.CPUPeriod != 0, unsupported)
	problems.WithPath("cpu_quota").AddErrorIf(serviceConfig.CPUQuota != 0, unsupported)
	problems.WithPath("cpu_rt_period").AddErrorIf(serviceConfig.CPURTPeriod != 0, unsupported)
	problems.WithPath("cpu_rt_runtime").AddErrorIf(serviceConfig.CPURTRuntime != 0, unsupported)
	problems.WithPath("cpu_shares").AddErrorIf(serviceConfig.CPUShares != 0, unsupported)
	problems.WithPath("cpuset").AddErrorIf(serviceConfig.CPUSet != "", unsupported)

	problems.WithPath("cpus").AddErrorIf(serviceConfig.CPUS != 0, useResources)
	problems.WithPath("mem_limit").AddErrorIf(serviceConfig.MemLimit != 0, useResources)
	problems.WithPath("mem_reservation").AddErrorIf(serviceConfig.MemReservation != 0, useResources)
	problems.WithPath("memswap_limit").AddErrorIf(serviceConfig.MemSwapLimit != 0, useResources)
	problems.WithPath("mem_swappiness").AddErrorIf(serviceConfig.MemSwappiness != 0, useResources)

	problems.WithPath("pids_limit").AddErrorIf(serviceConfig.PidsLimit != 0, useResourcesLimitsPids)

	problems.WithPath("credential_spec").AddErrorIf(serviceConfig.CredentialSpec != nil, unsupported)
	problems.WithPath("device_cgroup_rules").AddErrorIf(len(serviceConfig.DeviceCgroupRules) > 0, unsupported)
	problems.WithPath("devices").AddErrorIf(len(serviceConfig.Devices) > 0, unsupported)
	problems.WithPath("domainname").AddErrorIf(serviceConfig.DomainName != "", unsupported)
	problems.WithPath("gpus").AddErrorIf(len(serviceConfig.Gpus) > 0, unsupported)
	problems.WithPath("ipc").AddErrorIf(serviceConfig.Ipc != "", unsupported)
	problems.WithPath("pid").AddErrorIf(serviceConfig.Pid != "", unsupported)
	problems.WithPath("uts").AddErrorIf(serviceConfig.Uts != "", unsupported)
	problems.WithPath("userns_mode").AddErrorIf(serviceConfig.UserNSMode != "", unsupported)

	problems.WithPath("log_driver").AddErrorIf(serviceConfig.LogDriver != "", useLogging)
	problems.WithPath("log_opt").AddErrorIf(len(serviceConfig.LogOpt) > 0, useLogging)

	problems.WithPath("mac_address").AddErrorIf(serviceConfig.MacAddress != "", unsupported)
	problems.WithPath("oom_kill_disable").AddErrorIf(serviceConfig.OomKillDisable, unsupported)
	problems.WithPath("oom_score_adj").AddErrorIf(serviceConfig.OomScoreAdj != 0, unsupported)
	problems.WithPath("privileged").AddErrorIf(serviceConfig.Privileged, unsupported)

	problems.WithPath("pull_policy").AddErrorIf(
		!slices.Contains([]string{
			"",
			types.PullPolicyAlways,
			types.PullPolicyMissing,
			types.PullPolicyIfNotPresent,
		}, serviceConfig.PullPolicy),
		"not supported by Swarm: nodes pull images themselves",
	)

	problems.WithPath("pull_refresh_after").AddErrorIf(serviceConfig.PullRefreshAfter != "", unsupported)
	problems.WithPath("runtime").AddErrorIf(serviceConfig.Runtime != "", unsupported)
	problems.WithPath("security_opt").AddErrorIf(len(serviceConfig.SecurityOpt) > 0, unsupported)
	problems.WithPath("shm_size").AddErrorIf(serviceConfig.ShmSize != 0, unsupported)
	problems.WithPath("storage_opt").AddErrorIf(len(serviceConfig.StorageOpt) > 0, unsupported)
	problems.WithPath("use_api_socket").AddErrorIf(serviceConfig.UseAPISocket, unsupported)
	problems.WithPath("volume_driver").AddErrorIf(serviceConfig.VolumeDriver != "", unsupported)
	problems.WithPath("volumes_from").AddErrorIf(len(serviceConfig.VolumesFrom) > 0, unsupported)

	problems.WithPath("healthcheck.start_interval").AddErrorIf(
		serviceConfig.HealthCheck != nil && serviceConfig.HealthCheck.StartInterval != nil,
		unsupported,
	)

	for i, tmpfs := range serviceConfig.Tmpfs {
		problems.WithPath(fmt.Sprintf("tmpfs[%d]", i)).AddErrorIf(
			strings.Contains(tmpfs, ":"),
			"options are not supported by Swarm: use a tmpfs volume",
		)
	}
}

func validatePorts(problems installer.Problems, serviceConfig types.ServiceConfig) {
	for i, port := range serviceConfig.Ports {
		path := fmt.Sprintf("ports[%d]", i)

		problems.WithPath(path, "host_ip").AddErrorIf(port.HostIP != "", unsupported)
		problems.WithPath(path, "app_protocol").AddErrorIf(port.AppProtocol != "", unsupported)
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
			"selinux and recursive are not supported by Swarm",
		)
	}
}

func validateServiceNetworks(problems installer.Problems, serviceConfig types.ServiceConfig) {
	for _, networkKey := range slices.Sorted(maps.Keys(serviceConfig.Networks)) {
		serviceNetwork := serviceConfig.Networks[networkKey]

		problems.WithPath("networks", networkKey).AddErrorIf(
			serviceNetwork != nil &&
				(serviceNetwork.Ipv4Address != "" ||
					serviceNetwork.Ipv6Address != "" ||
					len(serviceNetwork.LinkLocalIPs) > 0 ||
					serviceNetwork.MacAddress != "" ||
					serviceNetwork.InterfaceName != "" ||
					serviceNetwork.GatewayPriority != 0 ||
					serviceNetwork.Priority != 0),
			"only aliases and driver_opts are supported by Swarm",
		)
	}
}

func validateDeploy(problems installer.Problems, serviceConfig types.ServiceConfig) {
	if serviceConfig.Deploy == nil {
		return
	}

	deployConfig := serviceConfig.Deploy
	deployProblems := problems.WithPath("deploy")

	deployProblems.WithPath("resources.reservations.devices").AddErrorIf(
		deployConfig.Resources.Reservations != nil &&
			len(deployConfig.Resources.Reservations.Devices) > 0,
		unsupported,
	)

	deployProblems.WithPath("resources.limits").AddErrorIf(
		deployConfig.Resources.Limits != nil &&
			(len(deployConfig.Resources.Limits.Devices) > 0 ||
				len(deployConfig.Resources.Limits.GenericResources) > 0),
		"only cpus, memory and pids are supported by Swarm",
	)
}

func validateServiceName(problems installer.Problems, project *types.Project, serviceName string) {
	swarmServiceName := convert.NewNamespace(project.Name).FormatServiceName(serviceName)

	problems.WithPath("name").AddErrorIf(
		len(swarmServiceName) > 63,
		fmt.Sprintf(
			"the service name %s has %d characters, but Swarm allows 63: use a shorter stack name",
			swarmServiceName,
			len(swarmServiceName),
		),
	)
}

func validateNetworks(problems installer.Problems, project *types.Project) {
	for _, networkKey := range slices.Sorted(maps.Keys(project.Networks)) {
		network := project.Networks[networkKey]
		if network.External {
			continue // nemo, or the user, created it
		}
		networkProblems := problems.WithPath("networks", networkKey)

		networkProblems.WithPath("enable_ipv4").AddErrorIf(network.EnableIPv4 != nil, unsupported)
		networkProblems.WithPath("enable_ipv6").AddErrorIf(network.EnableIPv6 != nil, unsupported)

		for i, pool := range network.Ipam.Config {
			networkProblems.WithPath(fmt.Sprintf("ipam.config[%d].aux_addresses", i)).AddErrorIf(
				pool != nil && len(pool.AuxiliaryAddresses) > 0,
				unsupported,
			)
		}
	}
}

func validateConfigs(problems installer.Problems, project *types.Project) {
	for _, configKey := range slices.Sorted(maps.Keys(project.Configs)) {
		config := project.Configs[configKey]
		configProblems := problems.WithPath("configs", configKey)

		configProblems.WithPath("driver").AddErrorIf(
			config.Driver != "" || len(config.DriverOpts) > 0,
			unsupported,
		)

		configProblems.WithPath("template_driver").AddErrorIf(
			config.TemplateDriver != "",
			unsupported,
		)

		nameLength := len(config.Name) + contentHashLength
		configProblems.WithPath("name").AddErrorIf(
			!bool(config.External) && nameLength > 64,
			fmt.Sprintf(
				"%s has %d characters with its content hash, but Swarm allows 64: use a shorter stack name",
				config.Name,
				nameLength,
			),
		)
	}
}

func validateSecrets(problems installer.Problems, project *types.Project) {
	for _, secretKey := range slices.Sorted(maps.Keys(project.Secrets)) {
		secret := project.Secrets[secretKey]
		secretProblems := problems.WithPath("secrets", secretKey)

		secretProblems.WithPath("driver").AddErrorIf(
			secret.Driver != "" || len(secret.DriverOpts) > 0,
			unsupported,
		)

		secretProblems.WithPath("template_driver").AddErrorIf(
			secret.TemplateDriver != "",
			unsupported,
		)

		nameLength := len(secret.Name) + contentHashLength
		secretProblems.WithPath("name").AddErrorIf(
			!bool(secret.External) && nameLength > 64,
			fmt.Sprintf(
				"%s has %d characters with its content hash, but Swarm allows 64: use a shorter stack name",
				secret.Name,
				nameLength,
			),
		)
	}
}
