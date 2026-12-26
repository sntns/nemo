package convert

import (
	"regexp"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/moby/moby/api/types/container"

	"github.com/sntns/nemo/next/pkg/docker"
)

// cdiDeviceID is the ID of a device of the Container Device Interface, written
// VENDOR/CLASS=NAME, such as nvidia.com/gpu=0. Docker finds the device by this ID:
// it is not a path of the host.
var cdiDeviceID = regexp.MustCompile(`^[A-Za-z]([A-Za-z0-9_.-]*[A-Za-z0-9])?/[A-Za-z]([A-Za-z0-9_-]*[A-Za-z0-9])?=[A-Za-z0-9]([A-Za-z0-9_.:-]*[A-Za-z0-9])?$`)

// convertResources converts the resources of a service. A compose document may
// give them in two places: cpus, mem_limit and the others, or deploy.resources.
// As with docker compose, the first place wins.
func convertResources(serviceConfig types.ServiceConfig) container.Resources {
	resources := container.Resources{
		NanoCPUs:          docker.NanoCPUs(serviceConfig.CPUS),
		Memory:            int64(serviceConfig.MemLimit),
		MemoryReservation: int64(serviceConfig.MemReservation),
		MemorySwap:        int64(serviceConfig.MemSwapLimit),
		CPUShares:         serviceConfig.CPUShares,
		CPUPeriod:         serviceConfig.CPUPeriod,
		CPUQuota:          serviceConfig.CPUQuota,
		CpusetCpus:        serviceConfig.CPUSet,
		CgroupParent:      serviceConfig.CgroupParent,
		DeviceCgroupRules: serviceConfig.DeviceCgroupRules,
		Ulimits:           docker.Ulimits(serviceConfig.Ulimits),
	}
	if serviceConfig.MemSwappiness != 0 {
		memorySwappiness := int64(serviceConfig.MemSwappiness)
		resources.MemorySwappiness = &memorySwappiness
	}
	if serviceConfig.OomKillDisable {
		oomKillDisable := true
		resources.OomKillDisable = &oomKillDisable
	}
	if serviceConfig.PidsLimit != 0 {
		pidsLimit := serviceConfig.PidsLimit
		resources.PidsLimit = &pidsLimit
	}
	var cdiDeviceIDs []string
	for _, device := range serviceConfig.Devices {
		if device.Source == device.Target && cdiDeviceID.MatchString(device.Source) {
			cdiDeviceIDs = append(cdiDeviceIDs, device.Source)
			continue
		}
		resources.Devices = append(resources.Devices, container.DeviceMapping{
			PathOnHost:        device.Source,
			PathInContainer:   device.Target,
			CgroupPermissions: device.Permissions,
		})
	}

	if len(cdiDeviceIDs) > 0 {
		resources.DeviceRequests = append(resources.DeviceRequests, container.DeviceRequest{
			Driver:    "cdi",
			DeviceIDs: cdiDeviceIDs,
		})
	}

	if serviceConfig.Deploy == nil {
		return resources
	}
	limits := serviceConfig.Deploy.Resources.Limits
	if limits != nil {
		if resources.NanoCPUs == 0 {
			resources.NanoCPUs = docker.NanoCPUs(limits.NanoCPUs.Value())
		}
		if resources.Memory == 0 {
			resources.Memory = int64(limits.MemoryBytes)
		}
		if resources.PidsLimit == nil && limits.Pids != 0 {
			pidsLimit := limits.Pids
			resources.PidsLimit = &pidsLimit
		}
	}
	reservations := serviceConfig.Deploy.Resources.Reservations
	if reservations != nil && resources.MemoryReservation == 0 {
		resources.MemoryReservation = int64(reservations.MemoryBytes)
	}
	return resources
}
