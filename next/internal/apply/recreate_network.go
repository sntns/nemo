package apply

import (
	"context"

	"github.com/sntns/nemo/next/internal/load"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/plan"
)

// recreateNetwork replaces a network by the one that the bundles declare now.
func (e *planExecution) recreateNetwork(ctx context.Context, node plan.Node) error {
	declaredNetwork, isDeclared := load.FindNetwork(e.manifestBundles.Bundles, node.Name)
	if !isDeclared {
		return errdefs.Errorf(errdefs.ErrNotFound, "%s is no longer declared by any installation", node.ID)
	}
	// It is not canceled with ctx: interrupted, it would leave services off the network.
	return e.NetworkManager.RecreateNetwork(context.WithoutCancel(ctx), declaredNetwork)
}
