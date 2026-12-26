package apply

import (
	"context"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/plan"
)

// removeImage removes an image from the target. It returns true if the image is in
// use: it stays then, and that is no failure.
func (e *planExecution) removeImage(ctx context.Context, node plan.Node) (bool, error) {
	// The run objects of the stack use its images.
	e.removeRecordedRunObjects(ctx)
	err := e.ImageRemover.RemoveImage(ctx, node.Name)
	if errdefs.IsConflict(err) {
		return true, nil
	}
	return false, err
}
