package planinput

import (
	"context"
	"maps"
	"slices"

	"github.com/sntns/nemo/next/internal/planner"
	"github.com/sntns/nemo/next/pkg/plan"
	"github.com/sntns/nemo/next/pkg/target"
)

// addDeclaredVolumes adds the volumes of the stack that the bundle of an
// installation declares. One declared the same way twice is one volume of two
// installations.
func addDeclaredVolumes(volumes []planner.Volume, installation string, declaredVolumes []target.Volume) []planner.Volume {
	for _, declaredVolume := range declaredVolumes {
		index := slices.IndexFunc(volumes, func(volume planner.Volume) bool {
			return volume.Name == declaredVolume.Name && volume.Hash == declaredVolume.Hash && maps.Equal(volume.Labels, declaredVolume.Labels)
		})
		if index < 0 {
			index = len(volumes)
			volumes = append(volumes, planner.Volume{Volume: declaredVolume})
		}
		volumes[index].DeclaredBy = append(volumes[index].DeclaredBy, installation)
	}
	return volumes
}

// inspectUpVolumes asks the target for the volumes that are declared. The stack's
// others are removed only when a person asks. It says of each installation which
// volumes it is to be on.
func (b Builder) inspectUpVolumes(ctx context.Context, input *planner.Input) error {
	volumes := make([]target.Volume, len(input.Volumes))
	for i, volume := range input.Volumes {
		volumes[i] = volume.Volume
	}
	inspections, err := b.VolumeManager.InspectVolumes(ctx, volumes)
	if err != nil {
		return err
	}

	for i := range input.Volumes {
		volume := &input.Volumes[i]
		slices.Sort(volume.DeclaredBy)
		volume.Inspection = inspections[i]

		for j := range input.Desired {
			desiredInstallation := &input.Desired[j]
			if !slices.Contains(volume.DeclaredBy, desiredInstallation.Name) {
				continue
			}
			if desiredInstallation.ObjectIDs == nil {
				desiredInstallation.ObjectIDs = map[string]string{}
			}
			volumeID := "" // the plan creates it
			if planner.MustKeepVolume(*volume) {
				volumeID = volume.Inspection.ID
			}
			desiredInstallation.ObjectIDs[plan.NodeID(plan.KindVolume, volume.Name)] = volumeID
		}
	}
	return nil
}
