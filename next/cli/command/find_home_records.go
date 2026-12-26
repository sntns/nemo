package command

import (
	"context"

	"github.com/sntns/nemo/next/pkg/engine"
)

// findHomeRecords finds the records that a stack still has in the home, although its
// manifest gives another place. homeStack is the stack with these records, and with the
// target of the manifest as its TargetID: the home may have other targets.
//
// This function connects to the target, because only the target can tell whether the home
// has its records. If the home has nothing installed on this target, its records are those
// of another stack of the same name, and isFound is false.
func findHomeRecords(ctx context.Context, nemoEngine *engine.Engine, stack engine.Stack) (homeStack engine.Stack, homeLocation string, isFound bool, err error) {
	if stack.Manifest == nil || stack.Manifest.Records == "" {
		return engine.Stack{}, "", false, nil
	}
	homeManifest := *stack.Manifest
	homeManifest.Records = ""
	homeStack = engine.Stack{Manifest: &homeManifest}
	homeRecords, homeRecordsInfo, err := nemoEngine.GetRecords(ctx, homeStack)
	if err != nil {
		return engine.Stack{}, "", false, err
	}
	if homeRecords == nil {
		return engine.Stack{}, "", false, nil
	}

	homeStack.TargetID, err = nemoEngine.GetTarget(ctx, stack)
	if err != nil {
		return engine.Stack{}, "", false, err
	}
	targetRecords, _ := homeRecords.SplitTarget(homeStack.TargetID)
	if targetRecords == nil {
		return engine.Stack{}, "", false, nil
	}
	for _, installation := range targetRecords.Installations {
		if installation.IsPresent() || installation.PendingRun != nil {
			return homeStack, homeRecordsInfo.Location, true, nil
		}
	}
	return engine.Stack{}, "", false, nil
}
