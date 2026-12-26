package convert

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/api/types/swarm"
)

// convertPorts converts the ports of a service and its deploy.endpoint_mode.
func convertPorts(serviceConfig types.ServiceConfig, deploy *types.DeployConfig) (*swarm.EndpointSpec, error) {
	endpointSpec := &swarm.EndpointSpec{Mode: swarm.ResolutionModeVIP}
	if deploy.EndpointMode != "" {
		endpointSpec.Mode = swarm.ResolutionMode(strings.ToLower(deploy.EndpointMode))
	}
	for _, servicePort := range serviceConfig.Ports {
		// Swarm chooses the port if it is 0.
		var publishedPort uint64
		if servicePort.Published != "" {
			parsedPort, err := strconv.ParseUint(servicePort.Published, 10, 16)
			if err != nil {
				return nil, fmt.Errorf("published port %q: Swarm takes a single port, from 0 to 65535, not a range", servicePort.Published)
			}
			publishedPort = parsedPort
		}
		endpointSpec.Ports = append(endpointSpec.Ports, swarm.PortConfig{
			Name:          servicePort.Name,
			Protocol:      network.IPProtocol(servicePort.Protocol),
			TargetPort:    servicePort.Target,
			PublishedPort: uint32(publishedPort),
			PublishMode:   swarm.PortConfigPublishMode(servicePort.Mode),
		})
	}
	return endpointSpec, nil
}
