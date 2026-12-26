package docker

import (
	"maps"
	"slices"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/moby/moby/api/types/container"
)

// Ulimits converts the ulimits of a compose service. They are sorted by name, so
// that the same ulimits always have the same hash.
func Ulimits(composeUlimits map[string]*types.UlimitsConfig) []*container.Ulimit {
	var ulimits []*container.Ulimit
	for _, name := range slices.Sorted(maps.Keys(composeUlimits)) {
		composeUlimit := composeUlimits[name]
		ulimit := &container.Ulimit{
			Name: name,
			Soft: int64(composeUlimit.Soft),
			Hard: int64(composeUlimit.Hard),
		}
		if composeUlimit.Single != 0 {
			ulimit.Soft = int64(composeUlimit.Single)
			ulimit.Hard = int64(composeUlimit.Single)
		}
		ulimits = append(ulimits, ulimit)
	}
	return ulimits
}
