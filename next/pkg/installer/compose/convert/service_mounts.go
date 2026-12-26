package convert

import (
	"fmt"
	"os"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/moby/moby/api/types/mount"
)

// convertMounts converts the volumes of a service.
func convertMounts(serviceConfig types.ServiceConfig, volumes types.Volumes) ([]mount.Mount, error) {
	var mounts []mount.Mount
	for _, serviceVolume := range serviceConfig.Volumes {
		serviceMount := mount.Mount{
			Type:        mount.Type(serviceVolume.Type),
			Source:      serviceVolume.Source,
			Target:      serviceVolume.Target,
			ReadOnly:    serviceVolume.ReadOnly,
			Consistency: mount.Consistency(serviceVolume.Consistency),
		}

		switch serviceVolume.Type {
		case types.VolumeTypeVolume, "":
			serviceMount.Type = mount.TypeVolume
			// A volume without a source is an anonymous volume.
			if serviceVolume.Source != "" {
				volume, ok := volumes[serviceVolume.Source]
				if !ok {
					return nil, fmt.Errorf("volume %s: undefined volume %q", serviceVolume.Target, serviceVolume.Source)
				}
				serviceMount.Source = volume.Name
			}
			if serviceVolume.Volume != nil {
				serviceMount.VolumeOptions = &mount.VolumeOptions{
					NoCopy:  serviceVolume.Volume.NoCopy,
					Subpath: serviceVolume.Volume.Subpath,
				}
			}

		case types.VolumeTypeBind:
			if serviceVolume.Bind != nil {
				serviceMount.BindOptions = &mount.BindOptions{
					Propagation:      mount.Propagation(serviceVolume.Bind.Propagation),
					CreateMountpoint: bool(serviceVolume.Bind.CreateHostPath),
				}
			}

		case types.VolumeTypeTmpfs:
			if serviceVolume.Tmpfs != nil {
				serviceMount.TmpfsOptions = &mount.TmpfsOptions{
					SizeBytes: int64(serviceVolume.Tmpfs.Size),
					Mode:      os.FileMode(serviceVolume.Tmpfs.Mode),
				}
			}

		case types.VolumeTypeNamedPipe:
			// It has no options.

		default:
			return nil, fmt.Errorf("volume %s: type %q is not supported by Compose", serviceVolume.Target, serviceVolume.Type)
		}

		mounts = append(mounts, serviceMount)
	}
	return mounts, nil
}
