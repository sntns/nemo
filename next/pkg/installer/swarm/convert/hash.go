package convert

import (
	"encoding/json"
	"maps"

	"github.com/moby/moby/api/types/swarm"
	"github.com/opencontainers/go-digest"

	"github.com/sntns/nemo/next/pkg/labels"
)

// HashService returns the hash of the spec of a service. A service that has another one
// is updated. The labels of the hash itself, of the revision and of the version
// are not in it: a new version of a bundle that changes nothing else restarts
// nothing.
func HashService(spec *swarm.ServiceSpec) (string, error) {
	hashedSpec := *spec
	hashedSpec.Labels = maps.Clone(spec.Labels)
	delete(hashedSpec.Labels, labels.Hash)
	delete(hashedSpec.Labels, labels.Revision)
	delete(hashedSpec.Labels, labels.Version)

	encodedSpec, err := json.Marshal(hashedSpec)
	if err != nil {
		return "", err
	}
	return digest.FromBytes(encodedSpec).Encoded(), nil
}
