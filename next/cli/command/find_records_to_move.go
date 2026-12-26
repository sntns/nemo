package command

import (
	"context"

	"github.com/sntns/nemo/next/pkg/engine"
)

// FindRecordsToMove finds the records that MoveHomeRecords would move, for a command that
// changes nothing. homeStack is the stack with its records in the home, for the target of
// its manifest only.
func FindRecordsToMove(ctx context.Context, nemoEngine *engine.Engine, stack engine.Stack) (homeStack engine.Stack, homeLocation string, isFound bool, err error) {
	homeStack, homeLocation, isFound, err = findHomeRecords(ctx, nemoEngine, stack)
	if err != nil {
		return engine.Stack{}, "", false, err
	}
	if !isFound {
		return engine.Stack{}, "", false, nil
	}
	// A nemo that was killed may have copied them already, and not removed them.
	hasRecordsToCopy, err := nemoEngine.HasRecordsToCopy(ctx, homeStack, stack)
	if err != nil {
		return engine.Stack{}, "", false, err
	}
	if !hasRecordsToCopy {
		return engine.Stack{}, "", false, nil
	}
	return homeStack, homeLocation, true, nil
}
