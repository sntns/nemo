package compose

import (
	"context"

	"github.com/sntns/nemo/next/pkg/installer"
)

// Uninstall removes all the containers of the installation, then its networks.
// The volumes stay, with their data.
func (d *Deployer) Uninstall(ctx context.Context, project *installer.Project) error {
	specs, err := newInstallationSpecs(project)
	if err != nil {
		return err
	}
	existingContainers, err := d.listContainersByService(ctx, project)
	if err != nil {
		return err
	}
	if err := d.removeServices(ctx, project, existingContainers); err != nil {
		return err
	}
	if err := d.removeNetworks(ctx, project, nil); err != nil {
		return err
	}
	return d.removeUnusedStackNetworks(ctx, project, specs.networks)
}
