package store

import (
	"context"
	"slices"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/records"
)

// HasRecordsToCopy returns true if CopyRecords would write something in the
// destination. If the destination has different records of the same target, the
// error is errdefs.ErrAlreadyExists.
func HasRecordsToCopy(ctx context.Context, source, destination *StackRecordsStore, targetID records.TargetID) (bool, error) {
	sourceRecords, err := source.Load(ctx)
	if err != nil {
		return false, err
	}

	// Without a target, every target is copied.
	targetIDs := []records.TargetID{targetID}
	if targetID.IsZero() && len(sourceRecords.ListInstallationsByOtherTarget()) > 0 {
		targetIDs = slices.DeleteFunc(sourceRecords.ListTargets(), records.TargetID.IsZero)
	}
	recordsByTarget := map[records.TargetID]*records.StackRecords{}
	for _, copiedTargetID := range targetIDs {
		targetStack, _ := sourceRecords.SplitTarget(copiedTargetID)
		if targetStack != nil {
			recordsByTarget[copiedTargetID] = targetStack
		}
	}
	if len(recordsByTarget) == 0 {
		return false, nil
	}

	destinationRecords, err := destination.Load(ctx)
	if err != nil {
		return false, err
	}
	if destinationRecords == nil {
		if targetID.IsZero() || len(sourceRecords.OtherTargets) == 0 {
			return true, nil
		}
		destinationRecords = &records.StackRecords{}
	}

	hasRecordsToCopy := false
	for _, copiedTargetID := range targetIDs {
		targetStack := recordsByTarget[copiedTargetID]
		if targetStack == nil {
			continue
		}
		hasChange, isMerged := destinationRecords.MergeTarget(targetStack, copiedTargetID)
		if !isMerged {
			return false, errdefs.Errorf(errdefs.ErrAlreadyExists, "stack %s has different records in two locations: %s and %s. Keep the correct records and move the others away, or give another name to one of the stacks",
				source.stackName, source.Describe(), destination.Describe())
		}
		if hasChange {
			hasRecordsToCopy = true
		}
	}
	return hasRecordsToCopy, nil
}
