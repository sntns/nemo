package runner

import (
	"cmp"
	"context"
	"slices"

	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/records"
)

// ListRunObjects returns the run objects of a stack on a target, and those of the
// runs that needed no target, the oldest first. If those that needed no target cannot be
// listed, it returns those of the target with the error.
func (r Runner) ListRunObjects(ctx context.Context, stackName string, targetID records.TargetID) ([]driver.RunObject, error) {
	runObjects, err := r.Driver.List(ctx, stackName, targetID)
	if err != nil {
		return nil, err
	}
	if !targetID.IsZero() {
		runObjectsWithoutTarget, err := r.Driver.List(ctx, stackName, records.TargetID{})
		if err != nil {
			return runObjects, err
		}
		runObjects = append(runObjects, runObjectsWithoutTarget...)
	}
	slices.SortFunc(runObjects, func(a, b driver.RunObject) int {
		return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), cmp.Compare(a.RunID, b.RunID))
	})
	return runObjects, nil
}
