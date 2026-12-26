package engine

import (
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/sntns/nemo/next/internal/store"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/records"
)

// RemoveRecordsOptions are the options of RemoveRecords.
type RemoveRecordsOptions struct {
	// Events receives the events of this call. If it is nil, they go to the sink of the
	// engine.
	Events event.Sink
	// Force removes the records of a stack that is still installed, or records that
	// cannot be read. What the stack has on its targets stays there.
	Force bool
	// DryRun returns the errors of a removal, and removes nothing.
	DryRun bool
}

// RemoveRecords removes the records of a stack, or only those of one target. It changes
// nothing on the targets. It returns an error if something is still installed, because no
// command could uninstall it afterwards, unless Force is true.
func (e *Engine) RemoveRecords(ctx context.Context, stack Stack, options RemoveRecordsOptions) (err error) {
	defer sanitizeError(&err)
	recordsBackend, _, err := e.openRecords(stack)
	if err != nil {
		return err
	}
	events := e.newBus(options.Events, stack.name(), "forget")
	endCommandStep := event.StartStep(events, event.Event{Action: event.ActionForget})
	defer func() { endCommandStep(err) }()
	recordsStore := e.newRecordsStore(recordsBackend, stack.name(), events)
	lockID, err := e.lockStack(ctx, recordsStore, "stack rm")
	if err != nil {
		return err
	}
	defer func() { err = e.unlockStack(ctx, recordsStore, events, lockID, err) }()

	// With Force, records that cannot be read are all removed
	stackRecords, err := recordsStore.Load(ctx)
	if err != nil && (!options.Force || !stack.TargetID.IsZero()) {
		return err
	}

	// Find what is installed: api, web on swarm k2x9
	installationsByTarget := map[string][]string{}
	for _, targetID := range stackRecords.ListTargets() {
		if !stack.TargetID.IsZero() && targetID != stack.TargetID {
			continue
		}
		stackRecords.SelectTarget(targetID)
		for _, installationName := range slices.Sorted(maps.Keys(stackRecords.Installations)) {
			installation := stackRecords.Installations[installationName]
			if installation.TargetID() != targetID {
				continue
			}
			if installation.IsPresent() || installation.PendingRun != nil {
				installationsByTarget[targetID.String()] = append(installationsByTarget[targetID.String()], installationName)
			}
		}
	}
	var targetTexts []string
	for _, targetName := range slices.Sorted(maps.Keys(installationsByTarget)) {
		targetText := strings.Join(installationsByTarget[targetName], ", ")
		if targetName != "" {
			targetText += " on " + targetName
		}
		targetTexts = append(targetTexts, targetText)
	}
	installedText := strings.Join(targetTexts, "; ")
	if installedText != "" && !options.Force {
		return errdefs.Errorf(errdefs.ErrPrecondition, "stack %s is still installed: %s", stack.name(), installedText)
	}
	if options.DryRun {
		return nil
	}
	if installedText != "" {
		events.Emit(event.Event{
			Kind: event.Warning,
			Text: "the records are removed, but nothing is uninstalled: " + installedText,
		})
	}

	// Remove the records, or only the part of the target if another part remains
	hasOtherTarget := slices.ContainsFunc(stackRecords.ListTargets(), func(targetID records.TargetID) bool {
		return targetID != stack.TargetID
	})
	if stack.TargetID.IsZero() || !hasOtherTarget {
		return recordsStore.Remove(ctx)
	}
	const keepAllRuns = 0
	recorder := store.NewRecorder(recordsStore, stackRecords, keepAllRuns, e.now)
	return recorder.Update(ctx, func(updatedRecords *records.StackRecords) {
		updatedRecords.RemoveTarget(stack.TargetID)
	})
}
