package convert

import (
	"fmt"
	"net"
	"net/netip"
	"strings"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
)

// convertNetworks converts the networks of a service, or its network_mode. The
// network mode that it returns is what Docker creates the container on: the
// network that has the highest priority.
func convertNetworks(project *types.Project, serviceConfig types.ServiceConfig) (container.NetworkMode, *network.NetworkingConfig, error) {
	if serviceConfig.NetworkMode != "" {
		// service:NAME is the network of a container of another service.
		serviceName, isService := strings.CutPrefix(serviceConfig.NetworkMode, "service:")
		if isService {
			return container.NetworkMode("container:" + ContainerName(project.Name, serviceName, 1)), nil, nil
		}
		return container.NetworkMode(serviceConfig.NetworkMode), nil, nil
	}

	var networkMode container.NetworkMode
	endpoints := map[string]*network.EndpointSettings{}
	for i, networkKey := range serviceConfig.NetworksByPriority() {
		networkConfig, ok := project.Networks[networkKey]
		if !ok {
			return "", nil, fmt.Errorf("undefined network %q", networkKey)
		}
		if i == 0 {
			networkMode = container.NetworkMode(networkConfig.Name)
		}

		// The other containers find this one by the name of the service.
		endpoint := &network.EndpointSettings{Aliases: []string{serviceConfig.Name}}
		endpoints[networkConfig.Name] = endpoint
		serviceNetwork := serviceConfig.Networks[networkKey]
		if serviceNetwork == nil {
			continue
		}
		endpoint.Aliases = append(endpoint.Aliases, serviceNetwork.Aliases...)
		endpoint.DriverOpts = serviceNetwork.DriverOpts
		endpoint.GwPriority = serviceNetwork.GatewayPriority

		// Addresses
		if serviceNetwork.Ipv4Address != "" || serviceNetwork.Ipv6Address != "" {
			endpoint.IPAMConfig = &network.EndpointIPAMConfig{}
		}
		if serviceNetwork.Ipv4Address != "" {
			ipv4Address, err := netip.ParseAddr(serviceNetwork.Ipv4Address)
			if err != nil {
				return "", nil, fmt.Errorf("networks.%s.ipv4_address: %w", networkKey, err)
			}
			endpoint.IPAMConfig.IPv4Address = ipv4Address
		}
		if serviceNetwork.Ipv6Address != "" {
			ipv6Address, err := netip.ParseAddr(serviceNetwork.Ipv6Address)
			if err != nil {
				return "", nil, fmt.Errorf("networks.%s.ipv6_address: %w", networkKey, err)
			}
			endpoint.IPAMConfig.IPv6Address = ipv6Address
		}
		if serviceNetwork.MacAddress != "" {
			macAddress, err := net.ParseMAC(serviceNetwork.MacAddress)
			if err != nil {
				return "", nil, fmt.Errorf("networks.%s.mac_address: %w", networkKey, err)
			}
			endpoint.MacAddress = network.HardwareAddr(macAddress)
		}
	}
	return networkMode, &network.NetworkingConfig{EndpointsConfig: endpoints}, nil
}
