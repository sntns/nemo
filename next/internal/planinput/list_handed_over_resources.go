package planinput

import (
	"cmp"

	"github.com/sntns/nemo/next/internal/load"
)

// listHandedOverNetworks returns the names of the networks that the manifest says are
// external. They may have the label of the stack, because nemo created them before: it
// must not remove them. If no bundle declares the network, only the manifest tells its
// name.
func (b Builder) listHandedOverNetworks(bundleSets ...map[string]load.RenderedBundle) []string {
	var networkNames []string
	for _, bundles := range bundleSets {
		for _, bundle := range bundles {
			networkNames = append(networkNames, bundle.HandedOverNetworks...)
		}
	}
	for networkKey, network := range b.Manifest.Networks {
		if network.External != nil && *network.External {
			networkNames = append(networkNames, cmp.Or(network.Name, networkKey))
		}
	}
	return networkNames
}

// listHandedOverVolumes returns the names of the volumes that the manifest says are
// external. Docker cannot remove the label of the stack from a volume that nemo created
// before: nothing on the target tells that it must stay.
func (b Builder) listHandedOverVolumes(bundleSets ...map[string]load.RenderedBundle) []string {
	var volumeNames []string
	for _, bundles := range bundleSets {
		for _, bundle := range bundles {
			volumeNames = append(volumeNames, bundle.HandedOverVolumes...)
		}
	}
	for volumeKey, volume := range b.Manifest.Volumes {
		if volume.External != nil && *volume.External {
			volumeNames = append(volumeNames, cmp.Or(volume.Name, volumeKey))
		}
	}
	return volumeNames
}
