package convert

import (
	"github.com/compose-spec/compose-go/v2/types"
	"github.com/moby/moby/api/types/swarm"

	"github.com/sntns/nemo/next/pkg/docker"
)

// convertResources converts deploy.resources.
func convertResources(composeResources types.Resources) *swarm.ResourceRequirements {
	resources := &swarm.ResourceRequirements{}

	limits := composeResources.Limits
	if limits != nil {
		resources.Limits = &swarm.Limit{
			NanoCPUs:    docker.NanoCPUs(limits.NanoCPUs.Value()),
			MemoryBytes: int64(limits.MemoryBytes),
			Pids:        limits.Pids,
		}
	}

	reservations := composeResources.Reservations
	if reservations != nil {
		resources.Reservations = &swarm.Resources{
			NanoCPUs:    docker.NanoCPUs(reservations.NanoCPUs.Value()),
			MemoryBytes: int64(reservations.MemoryBytes),
		}
		for _, genericResource := range reservations.GenericResources {
			if genericResource.DiscreteResourceSpec == nil {
				continue
			}
			resources.Reservations.GenericResources = append(resources.Reservations.GenericResources, swarm.GenericResource{
				DiscreteResourceSpec: &swarm.DiscreteGenericResource{
					Kind:  genericResource.DiscreteResourceSpec.Kind,
					Value: genericResource.DiscreteResourceSpec.Value,
				},
			})
		}
	}
	return resources
}
