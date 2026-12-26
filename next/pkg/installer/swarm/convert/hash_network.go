package convert

import (
	"encoding/json"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/opencontainers/go-digest"
)

// HashNetwork returns the hash of the declaration of a network. Swarm
// cannot change a network: gill returns an error for a network that has another hash.
// The labels of nemo are not in the hash: two installations of a stack may declare
// the same network.
func HashNetwork(networkConfig types.NetworkConfig) (string, error) {
	// The order of the fields is part of the hash.
	declaration, err := json.Marshal([]any{
		networkConfig.Driver,
		networkConfig.DriverOpts,
		networkConfig.Internal,
		networkConfig.Attachable,
		networkConfig.EnableIPv4,
		networkConfig.EnableIPv6,
		networkConfig.Ipam,
		networkConfig.Labels,
	})
	if err != nil {
		return "", err
	}
	return digest.FromBytes(declaration).Encoded(), nil
}
