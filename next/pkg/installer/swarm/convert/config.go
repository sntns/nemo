package convert

import (
	"fmt"
	"os"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/moby/moby/api/types/swarm"
)

// convertConfigs converts the configs of a service. configNames has the name of
// each config on the Swarm, by its key in the compose document. The references do
// not have the ID of the config, which exists only once the config is created: the
// caller adds it.
func convertConfigs(serviceConfig types.ServiceConfig, configNames map[string]string) ([]*swarm.ConfigReference, error) {
	var swarmReferences []*swarm.ConfigReference
	for _, configReference := range serviceConfig.Configs {
		configName, ok := configNames[configReference.Source]
		if !ok {
			return nil, fmt.Errorf("undefined config %q", configReference.Source)
		}
		file := &swarm.ConfigReferenceFileTarget{
			Name: configReference.Source,
			UID:  "0",
			GID:  "0",
			Mode: 0o444,
		}
		if configReference.Target != "" {
			file.Name = configReference.Target
		}
		if configReference.UID != "" {
			file.UID = configReference.UID
		}
		if configReference.GID != "" {
			file.GID = configReference.GID
		}
		if configReference.Mode != nil {
			file.Mode = os.FileMode(*configReference.Mode)
		}
		swarmReferences = append(swarmReferences, &swarm.ConfigReference{
			ConfigName: configName,
			File:       file,
		})
	}
	return swarmReferences, nil
}
