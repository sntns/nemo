package engine

import (
	"cmp"
	"maps"
	"slices"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/orchestrator"
	"github.com/sntns/nemo/next/pkg/records"
)

// addExpectedServices sets the number of containers that each service must have, as its
// installed bundle declares it. It also adds the services that the target does not have,
// because a Docker engine keeps no trace of a service that was removed by hand. The diagnostics
// are about the bundles that cannot be read.
func (s *stackSession) addExpectedServices(stackRecords *records.StackRecords, services []orchestrator.Service) ([]orchestrator.Service, errdefs.Diagnostics) {
	var installationNames []string
	for _, installationName := range slices.Sorted(maps.Keys(stackRecords.Installations)) {
		recordedInstallation := stackRecords.Installations[installationName]
		// After a run that failed, the services may be those of the previous bundle.
		if recordedInstallation.Installed && recordedInstallation.LastRun().Status == records.Succeeded {
			installationNames = append(installationNames, installationName)
		}
	}
	installedBundles := s.newBundleLoader().LoadInstalledBundles(stackRecords, installationNames)

	expectedServices := slices.Clone(services)
	for installationName, installedBundle := range installedBundles.Bundles {
		for serviceName, replicas := range installedBundle.Services {
			serviceIndex := slices.IndexFunc(expectedServices, func(service orchestrator.Service) bool {
				return service.Installation == installationName && service.Name == serviceName
			})
			if serviceIndex >= 0 {
				if !replicas.IsMinimum {
					expectedServices[serviceIndex].Desired = max(expectedServices[serviceIndex].Desired, replicas.Replicas)
				}
				continue
			}
			desiredReplicas := replicas.Replicas
			if replicas.IsMinimum {
				desiredReplicas = 1
			}
			if desiredReplicas > 0 {
				expectedServices = append(expectedServices, orchestrator.Service{
					Installation: installationName,
					Name:         serviceName,
					State:        "missing",
					Desired:      desiredReplicas,
				})
			}
		}
	}
	slices.SortFunc(expectedServices, func(first, second orchestrator.Service) int {
		return cmp.Or(
			cmp.Compare(first.Installation, second.Installation),
			cmp.Compare(first.Name, second.Name),
		)
	})
	return expectedServices, installedBundles.Problems
}
