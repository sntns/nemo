package convert

import (
	"fmt"
	"os"
	"strings"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/moby/moby/api/types/mount"

	"github.com/sntns/nemo/next/pkg/labels"
)

// convertMounts converts the volumes and the tmpfs of a service.
func convertMounts(serviceConfig types.ServiceConfig, volumes types.Volumes, installationLabels map[string]string) ([]mount.Mount, error) {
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
			if serviceVolume.Tmpfs != nil || serviceVolume.Bind != nil {
				return nil, fmt.Errorf("volume %s: tmpfs and bind options are incompatible with type volume", serviceVolume.Target)
			}
			serviceMount.Type = mount.TypeVolume
			if serviceVolume.Source == "" {
				// It is an anonymous volume.
				mounts = append(mounts, serviceMount)
				continue
			}
			volume, ok := volumes[serviceVolume.Source]
			if !ok {
				return nil, fmt.Errorf("volume %s: undefined volume %q", serviceVolume.Target, serviceVolume.Source)
			}
			serviceMount.Source = volume.Name
			serviceMount.VolumeOptions = &mount.VolumeOptions{}
			if serviceVolume.Volume != nil {
				serviceMount.VolumeOptions.NoCopy = serviceVolume.Volume.NoCopy
				serviceMount.VolumeOptions.Subpath = serviceVolume.Volume.Subpath
			}
			// Swarm creates the volume on each node that runs a task, from what the
			// mount says: it needs the labels and the driver.
			if !volume.External {
				serviceMount.VolumeOptions.Labels = labels.Merge(volume.Labels, installationLabels)
				if volume.Driver != "" || volume.DriverOpts != nil {
					serviceMount.VolumeOptions.DriverConfig = &mount.Driver{
						Name:    volume.Driver,
						Options: volume.DriverOpts,
					}
				}
			}

		case types.VolumeTypeBind:
			if serviceVolume.Source == "" {
				return nil, fmt.Errorf("volume %s: a bind mount needs a source", serviceVolume.Target)
			}
			if serviceVolume.Volume != nil || serviceVolume.Tmpfs != nil {
				return nil, fmt.Errorf("volume %s: volume and tmpfs options are incompatible with type bind", serviceVolume.Target)
			}
			if serviceVolume.Bind != nil {
				serviceMount.BindOptions = &mount.BindOptions{
					Propagation: mount.Propagation(serviceVolume.Bind.Propagation),
				}
			}

		case types.VolumeTypeTmpfs:
			if serviceVolume.Source != "" {
				return nil, fmt.Errorf("volume %s: a tmpfs mount has no source", serviceVolume.Target)
			}
			if serviceVolume.Volume != nil || serviceVolume.Bind != nil {
				return nil, fmt.Errorf("volume %s: volume and bind options are incompatible with type tmpfs", serviceVolume.Target)
			}
			if serviceVolume.Tmpfs != nil {
				serviceMount.TmpfsOptions = &mount.TmpfsOptions{
					SizeBytes: int64(serviceVolume.Tmpfs.Size),
					Mode:      os.FileMode(serviceVolume.Tmpfs.Mode),
				}
			}

		case types.VolumeTypeNamedPipe:
			if serviceVolume.Source == "" {
				return nil, fmt.Errorf("volume %s: a named pipe mount needs a source", serviceVolume.Target)
			}

		default:
			return nil, fmt.Errorf("volume %s: type %q is not supported by Swarm", serviceVolume.Target, serviceVolume.Type)
		}

		mounts = append(mounts, serviceMount)
	}

	for _, tmpfs := range serviceConfig.Tmpfs {
		mounts = append(mounts, mount.Mount{
			Type:   mount.TypeTmpfs,
			Target: strings.TrimSpace(tmpfs),
		})
	}
	return mounts, nil
}
