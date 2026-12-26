package engine

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/sntns/nemo/next/internal/load"
	"github.com/sntns/nemo/next/internal/operation"
	"github.com/sntns/nemo/next/internal/runner"
	"github.com/sntns/nemo/next/internal/store"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/manifest"
	"github.com/sntns/nemo/next/pkg/plan"
	"github.com/sntns/nemo/next/pkg/records"
)

// InvokeOptions are the options of Invoke.
type InvokeOptions struct {
	// Events receives the events of this call. If it is nil, they go to the sink of the
	// engine.
	Events       event.Sink
	CallerInputs manifest.CallerInputs
}

// Invoke runs a custom action of a bundle, as porter invoke does, with the bundle and the
// inputs of the installation. If the action modifies the installation, Invoke takes the
// lock and records the run. If not, it records nothing.
func (e *Engine) Invoke(ctx context.Context, stack Stack, installationName, action string, options InvokeOptions) (_ *InvokeResult, err error) {
	defer sanitizeError(&err)
	if err := manifest.ValidateInstallationName(installationName); err != nil {
		return nil, err
	}

	// Open the stack
	session, err := e.openSession(stack, "invoke", options.Events, options.CallerInputs)
	if err != nil {
		return nil, err
	}
	defer func() { session.close(err) }()
	if err := session.openDriver(); err != nil {
		return nil, err
	}
	stackRecords, err := session.recordsStore.Load(ctx)
	if err != nil {
		return nil, err
	}

	// Connect the target, if something needs it, and select its part of the records. All the
	// installations count, not only this one: an action that modifies also records how the
	// runs of the others ended, if their nemo was killed.
	connection, err := session.connectTargetIfNeeded(ctx, plan.Request{}, stackRecords, load.ManifestBundles{})
	if err != nil {
		return nil, err
	}
	// SelectTarget does nothing without records, or if targetID is empty.
	stackRecords.SelectTarget(connection.targetID)

	// Check the action, then run it. An action that modifies is checked again under the
	// lock: this first check refuses a wrong one before it waits for the lock.
	installation, err := session.findInstallationToInvoke(ctx, connection, stackRecords, installationName)
	if err != nil {
		return nil, err
	}
	connection, err = session.connectTargetToInvoke(ctx, connection, installation)
	if err != nil {
		return nil, err
	}
	if err := session.checkAction(connection, stackRecords, installation, action); err != nil {
		return nil, err
	}
	if installation.Bundle.IsModifyingAction(action) {
		return session.invokeModifyingAction(ctx, connection, installationName, action)
	}
	return session.invokeReadOnlyAction(ctx, connection, stackRecords, installation, action)
}

// invokeReadOnlyAction runs an action that modifies nothing. Its run is not recorded.
func (s *stackSession) invokeReadOnlyAction(ctx context.Context, connection targetConnection, stackRecords *records.StackRecords, installation load.Installation, action string) (*InvokeResult, error) {
	installationName := installation.ManifestInstallation.Name
	bundle := installation.Bundle
	if err := s.loadInstallerImage(ctx, connection, installationName, bundle, action); err != nil {
		return nil, err
	}
	installerOperation, err := s.newOperationBuilder(connection, nil).BuildCustomOperation(ctx, s.newInputResolver(connection), stackRecords, installation, action)
	if err != nil {
		return nil, fmt.Errorf("%s: %s: %w", installationName, action, err)
	}

	installerRunner := s.newRunner()
	releaseSlot, err := installerRunner.AcquireSlot(ctx)
	if err != nil {
		return nil, err
	}
	defer releaseSlot()
	actionStep := event.Event{
		NodeID: operation.EventNodeID(installationName, action),
		Action: event.Action(action),
	}
	var installerResult runner.Result
	err = event.RunStep(s.events, actionStep, func() error {
		result, err := installerRunner.Run(ctx, installerOperation, bundle.IsBuiltByNemo(), nil)
		if err != nil {
			return fmt.Errorf("%s: %s: %w", installationName, action, err)
		}
		installerRunner.RemoveRunObject(ctx, installerOperation.RunReference)
		if result.Status == records.Canceled && ctx.Err() != nil {
			return fmt.Errorf("%s: %s: %w", installationName, action, ctx.Err())
		}
		if result.Status != records.Succeeded {
			return fmt.Errorf("%s: %s %s: %s", installationName, action, result.Status, result.ToRunResult().Message)
		}
		if len(result.LostOutputs) > 0 {
			return fmt.Errorf("%s: %s %s: outputs lost: %s", installationName, action, records.Failed, strings.Join(result.LostOutputs, ", "))
		}
		installerResult = result
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.newInvokeResult(installation, action, installerResult.Outputs), nil
}

// invokeModifyingAction runs an action that modifies the installation, and records its
// run. Another command may have changed the records before this one took the lock: they
// are read again.
func (s *stackSession) invokeModifyingAction(ctx context.Context, connection targetConnection, installationName, action string) (_ *InvokeResult, err error) {
	lockID, err := s.engine.lockStack(ctx, s.recordsStore, "installation invoke")
	if err != nil {
		return nil, err
	}
	defer func() { err = s.engine.unlockStack(ctx, s.recordsStore, s.events, lockID, err) }()
	stackRecords, err := s.recordsStore.Load(ctx)
	if err != nil {
		return nil, err
	}
	stackRecords.SelectTarget(connection.targetID)

	// Record the runs that ended after their nemo was killed
	bundleLoader := s.newBundleLoader()
	stackRecords, err = s.waitForRunningInstallers(ctx, connection, bundleLoader, stackRecords, []string{installationName})
	if err != nil {
		return nil, err
	}
	recorder := store.NewRecorder(s.recordsStore, stackRecords, s.getMaxRuns(), s.engine.now)
	recoveredRuns, err := s.newRecoverer(connection, bundleLoader, recorder).RecoverRuns(ctx, load.ManifestBundles{})
	if err != nil {
		return nil, err
	}
	for _, diagnostic := range slices.Concat(recoveredRuns.Notes, recoveredRuns.Warnings) {
		s.events.Emit(event.Event{
			Kind:   event.Warning,
			NodeID: s.getDiagnosticNodeID(diagnostic.Subject),
			Text:   diagnostic.Summary,
		})
	}
	for _, runningInstaller := range recoveredRuns.RunningInstallers {
		if runningInstaller.Installation == installationName {
			return nil, errdefs.Errorf(errdefs.ErrPrecondition, "%s: %s", installationName, runningInstaller.Describe())
		}
	}
	stackRecords = recorder.StackRecords()

	// Check the action again, with these records
	installation, err := s.findInstallationToInvoke(ctx, connection, stackRecords, installationName)
	if err != nil {
		return nil, err
	}
	connection, err = s.connectTargetToInvoke(ctx, connection, installation)
	if err != nil {
		return nil, err
	}
	if err := s.checkAction(connection, stackRecords, installation, action); err != nil {
		return nil, err
	}
	bundle := installation.Bundle

	// Remove the containers or the jobs of the runs that are now recorded
	installerRunner := s.newRunner()
	for _, runReference := range recoveredRuns.RemovableRunObjects {
		installerRunner.RemoveRunObject(ctx, runReference)
	}

	// Build the operation
	if err := s.loadInstallerImage(ctx, connection, installationName, bundle, action); err != nil {
		return nil, err
	}
	operationBuilder := s.newOperationBuilder(connection, recoveredRuns.PreviousRunIDs)
	installerOperation, err := operationBuilder.BuildCustomOperation(ctx, s.newInputResolver(connection), stackRecords, installation, action)
	if err != nil {
		return nil, fmt.Errorf("%s: %s: %w", installationName, action, err)
	}

	// Run it
	releaseSlot, err := installerRunner.AcquireSlot(ctx)
	if err != nil {
		return nil, err
	}
	defer releaseSlot()
	pendingRun := records.PendingRun{
		ID:                    installerOperation.RunID,
		Action:                action,
		Bundle:                bundle.ToRecord(),
		Dependencies:          installation.Dependencies,
		Target:                connection.targetID,
		LeavesNothingOnTarget: connection.isDocker() && !bundle.MustAccessTarget(),
	}
	actionStep := event.Event{
		NodeID: operation.EventNodeID(installationName, action),
		Action: event.Action(action),
	}
	var installerResult runner.Result
	err = event.RunStep(s.events, actionStep, func() error {
		result, recordedRun, err := installerRunner.RunAndRecord(ctx, recorder, installerOperation, pendingRun, bundle.JSON, bundle.IsBuiltByNemo())
		if err != nil {
			return fmt.Errorf("%s: %s: %w", installationName, action, err)
		}
		if recordedRun.Status == records.Canceled && ctx.Err() != nil {
			return fmt.Errorf("%s: %s: %w", installationName, action, ctx.Err())
		}
		if recordedRun.Status != records.Succeeded {
			return fmt.Errorf("%s: %s %s: %s", installationName, action, recordedRun.Status, recordedRun.Message)
		}
		installerResult = result
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.newInvokeResult(installation, action, installerResult.Outputs), nil
}
