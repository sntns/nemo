package store

import (
	"context"

	"github.com/sntns/nemo/next/pkg/records"
)

// RemoveCopiedRecords removes from the source what CopyRecords copied.
func RemoveCopiedRecords(ctx context.Context, source *StackRecordsStore, targetID records.TargetID) error {
	sourceRecords, err := source.Load(ctx)
	if err != nil {
		return err
	}
	if sourceRecords == nil {
		return nil
	}
	targetStack, remainingStack := sourceRecords.SplitTarget(targetID)
	if targetStack == nil {
		return nil
	}
	if remainingStack == nil {
		return source.Remove(ctx)
	}
	return source.saveStackRecords(ctx, remainingStack)
}
