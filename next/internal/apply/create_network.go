package apply

import (
	"context"

	"github.com/sntns/nemo/next/internal/load"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/plan"
)

// createNetwork creates a network as the bundles declare it. The records do not have
// it: the labels of the network say whose it is.
func (e *planExecution) createNetwork(ctx context.Context, node plan.Node) error {
	declaredNetwork, isDeclared := load.FindNetwork(e.manifestBundles.Bundles, node.Name)
	if !isDeclared {
		return errdefs.Errorf(errdefs.ErrNotFound, "%s is no longer declared by any installation", node.ID)
	}
	return e.NetworkManager.CreateNetwork(ctx, declaredNetwork)
}
