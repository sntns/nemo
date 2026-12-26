package apply

import (
	"context"

	"github.com/sntns/nemo/next/pkg/plan"
)

func (e *planExecution) removeNetwork(ctx context.Context, node plan.Node) error {
	return e.NetworkManager.RemoveNetwork(ctx, node.Name)
}
