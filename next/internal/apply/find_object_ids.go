package apply

import (
	"context"

	"github.com/sntns/nemo/next/internal/load"
	"github.com/sntns/nemo/next/pkg/plan"
)

// findObjectIDs returns the IDs, on the target, of the networks and the volumes of the
// stack that a bundle uses. The keys are the IDs of their nodes in a plan.
func (e *planExecution) findObjectIDs(ctx context.Context, bundle load.RenderedBundle) (map[string]string, error) {
	if len(bundle.Networks) == 0 && len(bundle.Volumes) == 0 {
		return nil, nil
	}
	// Only a bundle that nemo built has networks or volumes here, and the plan refuses it on
	// a target that does not have both managers.
	networkInspections, err := e.NetworkManager.InspectNetworks(ctx, bundle.Networks)
	if err != nil {
		return nil, err
	}
	volumeInspections, err := e.VolumeManager.InspectVolumes(ctx, bundle.Volumes)
	if err != nil {
		return nil, err
	}
	objectIDs := map[string]string{}
	for i, network := range bundle.Networks {
		objectIDs[plan.NodeID(plan.KindNetwork, network.Name)] = networkInspections[i].ID
	}
	for i, volume := range bundle.Volumes {
		objectIDs[plan.NodeID(plan.KindVolume, volume.Name)] = volumeInspections[i].ID
	}
	return objectIDs, nil
}
