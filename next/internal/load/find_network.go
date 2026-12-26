package load

import "github.com/sntns/nemo/next/pkg/target"

// FindNetwork returns the network of that name as one of these bundles declares
// it.
func FindNetwork(bundles map[string]RenderedBundle, networkName string) (target.Network, bool) {
	for _, bundle := range bundles {
		for _, network := range bundle.Networks {
			if network.Name == networkName {
				return network, true
			}
		}
	}
	return target.Network{}, false
}
