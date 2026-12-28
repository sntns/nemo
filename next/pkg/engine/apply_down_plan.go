package engine

import (
	"context"

	"github.com/sntns/nemo/next/internal/load"
	"github.com/sntns/nemo/next/internal/planner"
	"github.com/sntns/nemo/next/internal/store"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/orchestrator"
	"github.com/sntns/nemo/next/pkg/plan"
	"github.com/sntns/nemo/next/pkg/records"
)

// applyDownPlan runs a plan that PlanDown returned. It does what Down does, and returns
// an error if something changed since the plan.
func (e *Engine) applyDownPlan(ctx context.Context, stack Stack, reviewedPlan *plan.Plan, options ApplyOptions) (_ *Result, err error) {
	request := reviewedPlan.Request

	// Open the stack and lock it
	session, err := e.openSession(stack, "down", options.Events, options.CallerInputs)
	if err != nil {
		return nil, err
	}
	// This defer runs after that of unlockStack: the step of the command ends once the lock
	// is released.
	defer func() { session.close(err) }()
	if err := session.openDriver(); err != nil {
		return nil, err
	}
	lockID, err := e.lockStack(ctx, session.recordsStore, "down")
	if err != nil {
		return nil, err
	}
	defer func() { err = e.unlockStack(ctx, session.recordsStore, session.events, lockID, err) }()

	// Read the records
	stackRecords, err := session.recordsStore.Load(ctx)
	if err != nil {
		return nil, err
	}
	serial := int64(0)
	if stackRecords != nil {
		serial = stackRecords.Serial
	}
	if serial != reviewedPlan.Serial {
		return nil, errdefs.Errorf(errdefs.ErrConflict, "stack %s changed since the plan was made: the serial of the records is %d instead of %d. Plan again", stack.Manifest.Name, serial, reviewedPlan.Serial)
	}

	// Connect the target, if something needs it, and select its part of the records
	connection, err := session.connectTargetIfNeeded(ctx, request, stackRecords, load.ManifestBundles{})
	if err != nil {
		return nil, err
	}
	// SelectTarget does nothing without records, or if targetID is empty.
	stackRecords.SelectTarget(connection.targetID)
	if connection.targetID.String() != reviewedPlan.Target {
		return nil, errdefs.Errorf(errdefs.ErrConflict, "stack %s changed since the plan was made: the target is %s instead of %s. Plan again", stack.Manifest.Name, connection.targetID, reviewedPlan.Target)
	}

	// Record the runs that ended after their nemo was killed
	bundleLoader := session.newBundleLoader()
	bundleLoader.Digests = reviewedPlan.BundleDigests()
	stackRecords, err = session.waitForRunningInstallers(ctx, connection, bundleLoader, stackRecords, request.Installations)
	if err != nil {
		return nil, err
	}
	recorder := store.NewRecorder(session.recordsStore, stackRecords, session.getMaxRuns(), e.now)
	recoveredRuns, err := session.newRecoverer(connection, bundleLoader, recorder).RecoverRuns(ctx, load.ManifestBundles{})
	if err != nil {
		return nil, err
	}
	stackRecords = recorder.StackRecords()

	// Set this after the recovery, which may record the first bundle that has this image, and
	// before the plan: the orchestrator reads it when it runs gill on a node.
	session.gillImage = findGillImage(stackRecords)

	// List the services if the records have nothing installed: the plan reports a stack that
	// runs without records
	var services []orchestrator.Service
	if len(stackRecords.ListPresentVersions()) == 0 {
		services, err = connection.listServices(ctx)
		if err != nil {
			return nil, err
		}
	}

	// Plan again, and compare
	planInputBuilder := session.newPlanInputBuilder(connection, bundleLoader, recoveredRuns, services)
	planInput, installedBundles, err := planInputBuilder.BuildDownInput(ctx, request, stackRecords)
	if err != nil {
		return nil, err
	}
	downPlan, err := planner.PlanDown(planInput)
	if err != nil {
		return nil, err
	}
	session.emitPlan(downPlan, load.ManifestBundles{}, installedBundles)
	difference := reviewedPlan.DescribeDifference(sanitizeValue(downPlan))
	if difference != "" {
		return nil, errdefs.Errorf(errdefs.ErrConflict, "stack %s changed since the plan was made: %s. Plan again", stack.Manifest.Name, difference)
	}
	if stackRecords.Serial == 0 && len(downPlan.Nodes) == 0 {
		// The stack has no records and nothing to uninstall: do not create records.
		return sanitizeValue(&Result{
			Plan:    downPlan,
			Records: session.recordsInfo,
		}), nil
	}

	// Remove the containers or the jobs of the runs that are now recorded
	installerRunner := session.newRunner()
	for _, runReference := range recoveredRuns.RemovableRunObjects {
		installerRunner.RemoveRunObject(ctx, runReference)
	}

	// Apply
	applier := session.newApplier(connection, recorder, recoveredRuns.PreviousRunIDs)
	applyResult, err := applier.Apply(ctx, downPlan, load.ManifestBundles{}, installedBundles)
	if applyResult == nil {
		return nil, err // no node ran
	}
	result := &Result{
		Plan:    downPlan,
		Nodes:   applyResult.Nodes,
		Serial:  applyResult.Serial,
		Records: session.recordsInfo,
	}
	if err != nil {
		return sanitizeValue(result), err
	}
	if applyResult.Status != records.Succeeded {
		// sanitizeError also cleans the result that the error has.
		return sanitizeValue(result), &ApplyError{Result: result}
	}
	return sanitizeValue(result), nil
}
