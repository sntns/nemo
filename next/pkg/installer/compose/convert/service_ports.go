package convert

import (
	"fmt"
	"net/netip"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/moby/moby/api/types/network"
)

// convertPorts converts the expose and the ports of a service. It returns all the
// ports of the container, and the ports of the host that lead to some of them.
func convertPorts(serviceConfig types.ServiceConfig) (network.PortSet, network.PortMap, error) {
	exposedPorts := network.PortSet{}
	var portBindings network.PortMap

	for _, expose := range serviceConfig.Expose {
		// It is a port, or a range such as 8000-8010.
		portRange, err := network.ParsePortRange(expose)
		if err != nil {
			return nil, nil, fmt.Errorf("expose %q: %w", expose, err)
		}
		for containerPort := range portRange.All() {
			exposedPorts[containerPort] = struct{}{}
		}
	}

	for _, servicePort := range serviceConfig.Ports {
		protocol := servicePort.Protocol
		if protocol == "" {
			protocol = "tcp"
		}
		containerPort, err := network.ParsePort(fmt.Sprintf("%d/%s", servicePort.Target, protocol))
		if err != nil {
			return nil, nil, fmt.Errorf("port %d: %w", servicePort.Target, err)
		}
		exposedPorts[containerPort] = struct{}{}

		if servicePort.Published != "" {
			// It is a port, or a range of which Docker chooses one that is free.
			_, err := network.ParsePortRange(servicePort.Published)
			if err != nil {
				return nil, nil, fmt.Errorf("published port %q: %w", servicePort.Published, err)
			}
		}
		// Without a published port, Docker chooses a free one.
		portBinding := network.PortBinding{HostPort: servicePort.Published}
		if servicePort.HostIP != "" {
			hostIP, err := netip.ParseAddr(servicePort.HostIP)
			if err != nil {
				return nil, nil, fmt.Errorf("port %d host_ip: %w", servicePort.Target, err)
			}
			portBinding.HostIP = hostIP
		}
		if portBindings == nil {
			portBindings = network.PortMap{}
		}
		portBindings[containerPort] = append(portBindings[containerPort], portBinding)
	}
	return exposedPorts, portBindings, nil
}
