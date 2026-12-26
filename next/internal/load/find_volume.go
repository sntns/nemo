package load

import "github.com/sntns/nemo/next/pkg/target"

// FindVolume returns the volume of that name as one of these bundles declares it.
func FindVolume(bundles map[string]RenderedBundle, volumeName string) (target.Volume, bool) {
	for _, bundle := range bundles {
		for _, volume := range bundle.Volumes {
			if volume.Name == volumeName {
				return volume, true
			}
		}
	}
	return target.Volume{}, false
}
