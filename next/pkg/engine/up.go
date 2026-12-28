package engine

import (
	"context"

	"github.com/sntns/nemo/next/internal/planner"
	"github.com/sntns/nemo/next/internal/store"
	"github.com/sntns/nemo/next/pkg/orchestrator"
	"github.com/sntns/nemo/next/pkg/records"
)

// Up brings a stack to the state of its manifest, under its lock. It records how the runs
// of a killed command ended, makes a plan, and applies it.
func (e *Engine) Up(ctx context.Context, stack Stack, options UpOptions) (_ *Result, err error) {
	defer sanitizeError(&err)
	request, err := newUpRequest(options)
	if err != nil {
		return nil, err
	}

	// Open the stack and lock it
	session, err := e.openSession(stack, "up", options.Events, options.CallerInputs)
	if err != nil {
		return nil, err
	}
	// This defer runs after that of unlockStack: the step of the command ends once the lock
	// is released.
	defer func() { session.close(err) }()
	if err := session.openDriver(); err != nil {
		return nil, err
	}
	lockID, err := e.lockStack(ctx, session.recordsStore, "up")
	if err != nil {
		return nil, err
	}
	defer func() { err = e.unlockStack(ctx, session.recordsStore, session.events, lockID, err) }()

	// Read the records and the bundles
	stackRecords, err := session.recordsStore.Load(ctx)
	if err != nil {
		return nil, err
	}
	bundleLoader := session.newBundleLoader()
	manifestBundles := session.loadManifestBundles(ctx, bundleLoader, request.Installations)

	// Connect the target, if something needs it, and select its part of the records
	connection, err := session.connectTargetIfNeeded(ctx, request, stackRecords, manifestBundles)
	if err != nil {
		return nil, err
	}
	// SelectTarget does nothing without records, or if targetID is empty.
	stackRecords.SelectTarget(connection.targetID)

	// Record the runs that ended after their nemo was killed. With CreateOnly, do not wait
	// for the installers that still run: they show that the stack exists already, and
	// checkStackIsNew refuses it.
	if !request.CreateOnly {
		stackRecords, err = session.waitForRunningInstallers(ctx, connection, bundleLoader, stackRecords, request.Installations)
		if err != nil {
			return nil, err
		}
	}
	recorder := store.NewRecorder(session.recordsStore, stackRecords, session.getMaxRuns(), e.now)
	recoveredRuns, err := session.newRecoverer(connection, bundleLoader, recorder).RecoverRuns(ctx, manifestBundles)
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
	if request.CreateOnly || len(stackRecords.ListPresentVersions()) == 0 {
		services, err = connection.listServices(ctx)
		if err != nil {
			return nil, err
		}
	}
	if request.CreateOnly {
		if err := session.checkStackIsNew(stackRecords, recoveredRuns.RunningInstallers, services); err != nil {
			return nil, err
		}
	}

	// Plan
	planInputBuilder := session.newPlanInputBuilder(connection, bundleLoader, recoveredRuns, services)
	planInput, installedBundles, err := planInputBuilder.BuildUpInput(ctx, request, stackRecords, manifestBundles)
	if err != nil {
		return nil, err
	}
	if options.CheckStatuses && len(planInput.Problems) == 0 {
		checkedInstallations := planner.ListInstallationsToCheck(planInput.Desired, stackRecords)
		planInput.Statuses, err = session.newStatusReader(connection).ReadStatuses(ctx, stackRecords, checkedInstallations, manifestBundles.Bundles)
		if err != nil {
			return nil, err
		}
	}
	upPlan, err := planner.PlanUp(planInput)
	if err != nil {
		return nil, err
	}
	session.emitPlan(upPlan, manifestBundles, installedBundles)

	// Remove the containers or the jobs of the runs that are now recorded
	installerRunner := session.newRunner()
	for _, runReference := range recoveredRuns.RemovableRunObjects {
		installerRunner.RemoveRunObject(ctx, runReference)
	}

	// Apply
	applier := session.newApplier(connection, recorder, recoveredRuns.PreviousRunIDs)
	applyResult, err := applier.Apply(ctx, upPlan, manifestBundles, installedBundles)
	if applyResult == nil {
		return nil, err // no node ran
	}
	result := &Result{
		Plan:    upPlan,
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
