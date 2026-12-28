package store

import (
	"context"
	"slices"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/records"
)

// CopyRecords copies the records of a target to another store, with the
// installations that leave nothing on a target. Without a target, it copies all the
// records. The source keeps them until RemoveCopiedRecords. If the destination has
// different records of the same target, the error is errdefs.ErrAlreadyExists and
// nothing is written.
func CopyRecords(ctx context.Context, source, destination *StackRecordsStore, targetID records.TargetID) error {
	sourceRecords, err := source.Load(ctx)
	if err != nil {
		return err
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
		return nil
	}

	destinationRecords, err := destination.Load(ctx)
	if err != nil {
		return err
	}
	if destinationRecords == nil {
		if targetID.IsZero() || len(sourceRecords.OtherTargets) == 0 {
			// The document is copied without a change, not even its serial: a plan that
			// was made with it can still be applied.
			document, err := source.store.Get(ctx)
			if err != nil {
				return err
			}
			return destination.store.Put(ctx, document)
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
			return errdefs.Errorf(errdefs.ErrAlreadyExists, "stack %s has different records in two locations: %s and %s. Keep the correct records and move the others away, or give another name to one of the stacks",
				source.stackName, source.Describe(), destination.Describe())
		}
		if hasChange {
			hasRecordsToCopy = true
		}
	}
	if !hasRecordsToCopy {
		return nil
	}

	// MergeTarget selects the target that it adds: the one that was selected in the
	// source is selected again.
	for _, recordedInstallation := range sourceRecords.Installations {
		if slices.Contains(targetIDs, recordedInstallation.TargetID()) {
			destinationRecords.SelectTarget(recordedInstallation.TargetID())
		}
	}
	return destination.saveStackRecords(ctx, destinationRecords)
}
