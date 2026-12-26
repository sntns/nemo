package installer

import (
	"maps"
	"slices"

	"github.com/compose-spec/compose-go/v2/types"
)

// sortServicesByDependencies returns the names of the services by level. The
// first level has the services that depend on no other. Each next level has the
// services that only depend on the levels before it. There is no cycle, because
// the loader of compose refuses one.
func sortServicesByDependencies(services types.Services) [][]string {
	var serviceLevels [][]string
	sortedServices := map[string]bool{}
	remainingServices := slices.Sorted(maps.Keys(services))
	for len(remainingServices) > 0 {
		var serviceLevel []string
		var laterServices []string
		for _, serviceName := range remainingServices {
			mustWait := false
			for dependencyName := range services[serviceName].DependsOn {
				_, ok := services[dependencyName]
				if ok && !sortedServices[dependencyName] {
					mustWait = true
				}
			}
			if mustWait {
				laterServices = append(laterServices, serviceName)
			} else {
				serviceLevel = append(serviceLevel, serviceName)
			}
		}
		for _, serviceName := range serviceLevel {
			sortedServices[serviceName] = true
		}
		serviceLevels = append(serviceLevels, serviceLevel)
		remainingServices = laterServices
	}
	return serviceLevels
}
