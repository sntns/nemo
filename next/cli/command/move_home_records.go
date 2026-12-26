package command

import (
	"context"

	"github.com/sntns/nemo/next/pkg/engine"
	"github.com/sntns/nemo/next/pkg/event"
)

// MoveHomeRecords moves the records that a stack still has in the home to the place that
// its manifest gives, as terraform init -migrate-state does. It moves only those of the
// target of the manifest. Every command that changes a stack calls it first. The operation
// is this command.
func MoveHomeRecords(ctx context.Context, nemoEngine *engine.Engine, stack engine.Stack, operation string, events event.Sink) error {
	homeStack, _, isFound, err := findHomeRecords(ctx, nemoEngine, stack)
	if err != nil {
		return err
	}
	if !isFound {
		return nil
	}
	return nemoEngine.CopyRecords(ctx, homeStack, stack, engine.CopyRecordsOptions{
		Events:       events,
		Operation:    operation,
		RemoveSource: true,
	})
}
