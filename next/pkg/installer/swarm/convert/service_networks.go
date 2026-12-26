package convert

import (
	"fmt"
	"maps"
	"slices"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/swarm"
)

// convertNetworks converts the networks of a service. They are sorted by key.
func convertNetworks(serviceConfig types.ServiceConfig, networks types.Networks) ([]swarm.NetworkAttachmentConfig, error) {
	var attachments []swarm.NetworkAttachmentConfig
	for _, networkKey := range slices.Sorted(maps.Keys(serviceConfig.Networks)) {
		networkConfig, ok := networks[networkKey]
		if !ok {
			return nil, fmt.Errorf("undefined network %q", networkKey)
		}
		attachment := swarm.NetworkAttachmentConfig{Target: networkConfig.Name}
		serviceNetwork := serviceConfig.Networks[networkKey]
		if serviceNetwork != nil {
			attachment.Aliases = serviceNetwork.Aliases
			attachment.DriverOpts = serviceNetwork.DriverOpts
		}
		// The other services find this one by its name. Docker refuses an alias on
		// its own networks, such as host.
		if container.NetworkMode(networkConfig.Name).IsUserDefined() {
			attachment.Aliases = append(attachment.Aliases, serviceConfig.Name)
		}
		attachments = append(attachments, attachment)
	}
	return attachments, nil
}
