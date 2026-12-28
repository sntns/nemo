package apply

import (
	"context"

	"github.com/sntns/nemo/internal/load"
	"github.com/sntns/nemo/pkg/errdefs"
	"github.com/sntns/nemo/pkg/plan"
)

// createVolume creates a volume as the bundles declare it. The records do not have
// it: the labels of the volume say whose it is.
func (e *planExecution) createVolume(ctx context.Context, node plan.Node) error {
	declaredVolume, isDeclared := load.FindVolume(e.manifestBundles.Bundles, node.Name)
	if !isDeclared {
		return errdefs.Errorf(errdefs.ErrNotFound, "%s is no longer declared by any installation", node.ID)
	}
	return e.VolumeManager.CreateVolume(ctx, declaredVolume)
}
