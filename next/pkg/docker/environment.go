package docker

import (
	"slices"

	"github.com/compose-spec/compose-go/v2/types"
)

// Environment converts the environment of a compose service. It is sorted, so
// that the same variables always have the same hash.
func Environment(composeEnvironment types.MappingWithEquals) []string {
	var variables []string
	for name, value := range composeEnvironment {
		if value == nil {
			// Docker removes the variable if it has a name only.
			variables = append(variables, name)
			continue
		}
		variables = append(variables, name+"="+*value)
	}
	slices.Sort(variables)
	return variables
}
