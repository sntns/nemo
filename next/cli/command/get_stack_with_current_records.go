package command

import (
	"context"

	"github.com/sntns/nemo/next/pkg/engine"
)

// GetStackWithCurrentRecords returns the stack with its records where they are now, for a
// command that only reads. They are where the manifest says, unless the home still has
// them. In this case, the TargetID of the returned stack is set: the records are then only
// those of the target of the manifest. This function connects to the target if the home has
// records, because only the target can tell whether they are its own.
func GetStackWithCurrentRecords(ctx context.Context, nemoEngine *engine.Engine, stack engine.Stack) (engine.Stack, error) {
	homeStack, _, isFound, err := FindRecordsToMove(ctx, nemoEngine, stack)
	if err != nil {
		return engine.Stack{}, err
	}
	if isFound {
		return homeStack, nil
	}
	return stack, nil
}
