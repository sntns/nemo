package convert

import (
	"github.com/compose-spec/compose-go/v2/types"
	"github.com/moby/moby/api/types/volume"

	"github.com/sntns/nemo/next/pkg/labels"
)

// Volume converts a volume of the project.
func Volume(volumeConfig types.VolumeConfig, installationLabels map[string]string) *volume.Volume {
	return &volume.Volume{
		Name:    volumeConfig.Name,
		Driver:  volumeConfig.Driver,
		Options: volumeConfig.DriverOpts,
		Labels:  labels.Merge(volumeConfig.Labels, installationLabels),
	}
}
