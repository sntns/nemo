package apply

import (
	"context"

	"github.com/sntns/nemo/next/pkg/plan"
)

// removeVolume removes a volume with its data.
func (e *planExecution) removeVolume(ctx context.Context, node plan.Node) error {
	return e.VolumeManager.RemoveVolume(ctx, node.Name)
}
