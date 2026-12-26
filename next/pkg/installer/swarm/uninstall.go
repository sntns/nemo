package swarm

import (
	"context"

	"github.com/sntns/nemo/next/pkg/installer"
)

// Uninstall removes all the services of the installation, then its configs, its
// secrets and its networks. The volumes stay, with their data.
func (d *Deployer) Uninstall(ctx context.Context, project *installer.Project) error {
	specs, err := newInstallationSpecs(project)
	if err != nil {
		return err
	}
	existingServices, err := d.listServicesByName(ctx, project)
	if err != nil {
		return err
	}
	if err := d.removeServices(ctx, project, existingServices); err != nil {
		return err
	}
	if err := d.removeConfigs(ctx, project, nil); err != nil {
		return err
	}
	if err := d.removeSecrets(ctx, project, nil); err != nil {
		return err
	}
	if err := d.removeNetworks(ctx, project, nil); err != nil {
		return err
	}
	return d.removeUnusedStackNetworks(ctx, project, specs.networks)
}
