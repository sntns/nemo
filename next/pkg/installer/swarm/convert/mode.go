package convert

import (
	"fmt"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/moby/moby/api/types/swarm"
)

// convertMode converts deploy.mode and the number of replicas of a service, which
// is in deploy.replicas or in scale.
func convertMode(serviceConfig types.ServiceConfig, deploy *types.DeployConfig) (swarm.ServiceMode, error) {
	var replicas *uint64
	if serviceConfig.Scale != nil {
		scale := uint64(*serviceConfig.Scale)
		replicas = &scale
	}
	if deploy.Replicas != nil {
		deployReplicas := uint64(*deploy.Replicas)
		replicas = &deployReplicas
	}

	switch deploy.Mode {
	case "", "replicated":
		return swarm.ServiceMode{
			Replicated: &swarm.ReplicatedService{Replicas: replicas},
		}, nil
	case "replicated-job":
		return swarm.ServiceMode{
			ReplicatedJob: &swarm.ReplicatedJob{
				MaxConcurrent:    replicas,
				TotalCompletions: replicas,
			},
		}, nil
	case "global":
		if replicas != nil {
			return swarm.ServiceMode{}, fmt.Errorf("replicas cannot be set in %s mode", deploy.Mode)
		}
		return swarm.ServiceMode{Global: &swarm.GlobalService{}}, nil
	case "global-job":
		if replicas != nil {
			return swarm.ServiceMode{}, fmt.Errorf("replicas cannot be set in %s mode", deploy.Mode)
		}
		return swarm.ServiceMode{GlobalJob: &swarm.GlobalJob{}}, nil
	default:
		return swarm.ServiceMode{}, fmt.Errorf("unknown deploy mode %q", deploy.Mode)
	}
}
