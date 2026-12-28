package planner

import (
	"fmt"

	"github.com/sntns/nemo/next/pkg/errdefs"
)

// checkDeclaredNames refuses a service that two installations have: a stack is one
// compose project. It refuses a network and a volume too, unless both bundles give
// it a name: they may use the same word for things of their own.
func (p *planner) checkDeclaredNames() {
	networkOwners := map[string]string{}
	volumeOwners := map[string]string{}
	serviceOwners := map[string]string{}
	for _, desiredInstallation := range p.input.Desired {
		for _, networkName := range desiredInstallation.UnnamedNetworks {
			owner, isOwned := networkOwners[networkName]
			if isOwned {
				p.problems = append(p.problems, errdefs.NewErrorDiagnostic(desiredInstallation.Name, errdefs.ErrInvalid, "network %s is also declared by %s", networkName, owner).
					WithDetail(fmt.Sprintf("To share the network, add it to networks in the manifest, or set its name in both bundles (name: %s). Otherwise, one of the bundles must declare it under another key.", networkName)))
				continue
			}
			networkOwners[networkName] = desiredInstallation.Name
		}
		for _, volumeName := range desiredInstallation.UnnamedVolumes {
			owner, isOwned := volumeOwners[volumeName]
			if isOwned {
				p.problems = append(p.problems, errdefs.NewErrorDiagnostic(desiredInstallation.Name, errdefs.ErrInvalid, "volume %s is also declared by %s", volumeName, owner).
					WithDetail(fmt.Sprintf("To share the volume, add it to volumes in the manifest, or set its name in both bundles (name: %s). Otherwise, one of the bundles must declare it under another key.", volumeName)))
				continue
			}
			volumeOwners[volumeName] = desiredInstallation.Name
		}
		for _, serviceName := range desiredInstallation.ServiceNames {
			owner, isOwned := serviceOwners[serviceName]
			if isOwned {
				p.problems = append(p.problems, errdefs.NewErrorDiagnostic(desiredInstallation.Name, errdefs.ErrInvalid, "service %s is also declared by %s: the name of a service must be unique in a stack", serviceName, owner))
				continue
			}
			serviceOwners[serviceName] = desiredInstallation.Name
		}
	}
}
