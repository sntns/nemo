// Package convert turns a compose project into what Docker creates: the options
// of the containers of each service, the networks and the volumes, as docker
// compose does. It only computes. Its caller creates them.
//
// A container is created again if the JSON of its spec changes. What this package
// returns for a project must therefore stay the same, an empty list or a missing
// one included, or every installed container restarts.
package convert

import (
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"

	"github.com/sntns/nemo/next/pkg/docker"
	"github.com/sntns/nemo/next/pkg/labels"
)

// ServiceSpec is what the containers of a compose service are created from.
type ServiceSpec struct {
	Name       string
	Replicas   int
	Config     *container.Config
	Host       *container.HostConfig
	Networking *network.NetworkingConfig
	Platform   *ocispec.Platform
	// Files has the configs and the secrets of the service, sorted by path.
	Files []File

	// Service does not set the next fields. The caller sets them, and the hash is
	// the last one: it is that of the complete spec.

	// IsJob is true if the containers end, and run again at every install.
	IsJob bool
	// HasMissingContent is true if the content of a config or of a secret of the
	// service is unknown. The second part of the hash is then wrong.
	HasMissingContent bool
	// Condition is the state to wait for before the services that depend on this
	// one start.
	Condition Condition
	// Hash is what HashService returns.
	Hash string
}

// Service converts a compose service.
func Service(project *types.Project, serviceConfig types.ServiceConfig, installationLabels map[string]string) (*ServiceSpec, error) {
	// DNS
	var dnsServers []netip.Addr
	for _, dnsServer := range serviceConfig.DNS {
		address, err := netip.ParseAddr(dnsServer)
		if err != nil {
			return nil, fmt.Errorf("dns: %w", err)
		}
		dnsServers = append(dnsServers, address)
	}

	// Ports
	exposedPorts, portBindings, err := convertPorts(serviceConfig)
	if err != nil {
		return nil, err
	}

	// Volumes
	mounts, err := convertMounts(serviceConfig, project.Volumes)
	if err != nil {
		return nil, err
	}

	// Networks
	networkMode, networkingConfig, err := convertNetworks(project, serviceConfig)
	if err != nil {
		return nil, err
	}

	// Configs and secrets
	configFiles, err := convertConfigs(serviceConfig, project.Configs)
	if err != nil {
		return nil, err
	}
	secretFiles, err := convertSecrets(serviceConfig, project.Secrets)
	if err != nil {
		return nil, err
	}
	files := append(configFiles, secretFiles...)
	slices.SortFunc(files, func(left, right File) int {
		return strings.Compare(left.Path, right.Path)
	})

	// Platform
	var platform *ocispec.Platform
	if serviceConfig.Platform != "" {
		platformParts := strings.SplitN(serviceConfig.Platform, "/", 3)
		if len(platformParts) < 2 {
			return nil, fmt.Errorf("platform %q: expected os/architecture", serviceConfig.Platform)
		}
		platform = &ocispec.Platform{
			OS:           platformParts[0],
			Architecture: platformParts[1],
		}
		if len(platformParts) == 3 {
			platform.Variant = platformParts[2]
		}
	}

	// Stop timeout, in seconds
	var stopTimeout *int
	if serviceConfig.StopGracePeriod != nil {
		seconds := int(time.Duration(*serviceConfig.StopGracePeriod).Seconds())
		stopTimeout = &seconds
	}

	// Extra hosts, written host:IP
	var extraHosts []string
	for hostName, addresses := range serviceConfig.ExtraHosts {
		for _, address := range addresses {
			extraHosts = append(extraHosts, hostName+":"+address)
		}
	}
	slices.Sort(extraHosts)

	// tmpfs, written path or path:options
	var tmpfsOptions map[string]string
	if len(serviceConfig.Tmpfs) > 0 {
		tmpfsOptions = map[string]string{}
	}
	for _, tmpfs := range serviceConfig.Tmpfs {
		path, options, _ := strings.Cut(strings.TrimSpace(tmpfs), ":")
		tmpfsOptions[path] = options
	}

	// Volumes of other containers, written SERVICE[:MODE] or
	// container:CONTAINER[:MODE].
	var volumesFrom []string
	for _, volumeOwner := range serviceConfig.VolumesFrom {
		containerAndMode, isContainer := strings.CutPrefix(volumeOwner, "container:")
		if isContainer {
			volumesFrom = append(volumesFrom, containerAndMode)
			continue
		}
		serviceName, mode, hasMode := strings.Cut(volumeOwner, ":")
		containerName := ContainerName(project.Name, serviceName, 1)
		if hasMode {
			containerName += ":" + mode
		}
		volumesFrom = append(volumesFrom, containerName)
	}

	// Ipc and pid namespaces. service:NAME is that of a container of another
	// service.
	ipcMode := container.IpcMode(serviceConfig.Ipc)
	ipcServiceName, isIpcOfService := strings.CutPrefix(serviceConfig.Ipc, "service:")
	if isIpcOfService {
		ipcMode = container.IpcMode("container:" + ContainerName(project.Name, ipcServiceName, 1))
	}
	pidMode := container.PidMode(serviceConfig.Pid)
	pidServiceName, isPidOfService := strings.CutPrefix(serviceConfig.Pid, "service:")
	if isPidOfService {
		pidMode = container.PidMode("container:" + ContainerName(project.Name, pidServiceName, 1))
	}

	// Security options. Docker does not know systempaths=unconfined: as docker
	// compose does, send empty lists of the paths that Docker protects.
	securityOptions := slices.Clone(serviceConfig.SecurityOpt)
	var maskedPaths []string
	var readonlyPaths []string
	if slices.Contains(securityOptions, "systempaths=unconfined") {
		securityOptions = slices.DeleteFunc(securityOptions, func(securityOption string) bool {
			return securityOption == "systempaths=unconfined"
		})
		maskedPaths = []string{}
		readonlyPaths = []string{}
	}

	// Logs
	var logConfig container.LogConfig
	if serviceConfig.Logging != nil {
		logConfig = container.LogConfig{
			Type:   serviceConfig.Logging.Driver,
			Config: serviceConfig.Logging.Options,
		}
	}

	return &ServiceSpec{
		Name:     serviceConfig.Name,
		Replicas: serviceConfig.GetScale(),
		Config: &container.Config{
			Image:       serviceConfig.Image,
			Entrypoint:  serviceConfig.Entrypoint,
			Cmd:         serviceConfig.Command,
			Env:         docker.Environment(serviceConfig.Environment),
			Hostname:    serviceConfig.Hostname,
			Domainname:  serviceConfig.DomainName,
			User:        serviceConfig.User,
			WorkingDir:  serviceConfig.WorkingDir,
			Tty:         serviceConfig.Tty,
			OpenStdin:   serviceConfig.StdinOpen,
			StopSignal:  serviceConfig.StopSignal,
			StopTimeout: stopTimeout,
			Healthcheck: docker.Healthcheck(serviceConfig.HealthCheck),
			Labels: labels.Merge(serviceConfig.Labels, installationLabels, map[string]string{
				labels.Service: serviceConfig.Name,
				ServiceLabel:   serviceConfig.Name,
				OneoffLabel:    "False",
			}),
			ExposedPorts: exposedPorts,
		},
		Host: &container.HostConfig{
			NetworkMode:    networkMode,
			PortBindings:   portBindings,
			Mounts:         mounts,
			VolumesFrom:    volumesFrom,
			VolumeDriver:   serviceConfig.VolumeDriver,
			Tmpfs:          tmpfsOptions,
			DNS:            dnsServers,
			DNSOptions:     serviceConfig.DNSOpts,
			DNSSearch:      serviceConfig.DNSSearch,
			ExtraHosts:     extraHosts,
			RestartPolicy:  convertRestartPolicy(serviceConfig),
			Resources:      convertResources(serviceConfig),
			LogConfig:      logConfig,
			CapAdd:         serviceConfig.CapAdd,
			CapDrop:        serviceConfig.CapDrop,
			GroupAdd:       serviceConfig.GroupAdd,
			Privileged:     serviceConfig.Privileged,
			ReadonlyRootfs: serviceConfig.ReadOnly,
			SecurityOpt:    securityOptions,
			MaskedPaths:    maskedPaths,
			ReadonlyPaths:  readonlyPaths,
			IpcMode:        ipcMode,
			PidMode:        pidMode,
			UTSMode:        container.UTSMode(serviceConfig.Uts),
			UsernsMode:     container.UsernsMode(serviceConfig.UserNSMode),
			CgroupnsMode:   container.CgroupnsMode(serviceConfig.Cgroup),
			ShmSize:        int64(serviceConfig.ShmSize),
			Sysctls:        serviceConfig.Sysctls,
			Runtime:        serviceConfig.Runtime,
			StorageOpt:     serviceConfig.StorageOpt,
			Annotations:    serviceConfig.Annotations,
			Isolation:      container.Isolation(serviceConfig.Isolation),
			Init:           serviceConfig.Init,
			OomScoreAdj:    int(serviceConfig.OomScoreAdj),
		},
		Networking: networkingConfig,
		Platform:   platform,
		Files:      files,
	}, nil
}
