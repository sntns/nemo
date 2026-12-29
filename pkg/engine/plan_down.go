package engine

import (
	"context"

	"github.com/sntns/nemo/internal/load"
	"github.com/sntns/nemo/internal/planner"
	"github.com/sntns/nemo/pkg/orchestrator"
	"github.com/sntns/nemo/pkg/plan"
)

// PlanDown plans a down. It takes no lock and writes nothing. It reads how the runs of a
// killed command ended, and does not save it. Like Down, it first waits for the installers
// that already run for these installations, for the lock timeout at most.
//
// If an uninstall needs a credential that is not given, PlanDown returns an error, before
// anything is uninstalled.
func (e *Engine) PlanDown(ctx context.Context, stack Stack, options DownOptions) (_ *plan.Plan, err error) {
	defer sanitizeError(&err)
	request, err := newDownRequest(options)
	if err != nil {
		return nil, err
	}

	// Open the stack
	session, err := e.openSession(stack, "plan", options.Events, options.CallerInputs)
	if err != nil {
		return nil, err
	}
	defer func() { session.close(err) }()
	if err := session.openDriver(); err != nil {
		return nil, err
	}

	// Read the records
	stackRecords, err := session.recordsStore.Load(ctx)
	if err != nil {
		return nil, err
	}

	// Connect the target, if something needs it, and select its part of the records
	connection, err := session.connectTargetIfNeeded(ctx, request, stackRecords, load.ManifestBundles{})
	if err != nil {
		return nil, err
	}
	if err := session.checkRequiredTarget(connection, options.RequiredTarget); err != nil {
		return nil, err
	}
	// SelectTarget does nothing without records, or if targetID is empty.
	stackRecords.SelectTarget(connection.targetID)

	// Read the runs that ended after their nemo was killed
	bundleLoader := session.newBundleLoader()
	stackRecords, err = session.waitForRunningInstallers(ctx, connection, bundleLoader, stackRecords, request.Installations)
	if err != nil {
		return nil, err
	}
	stackRecords, recoveredRuns, err := session.recoverRunsWithoutLock(ctx, connection, bundleLoader, stackRecords, load.ManifestBundles{})
	if err != nil {
		return nil, err
	}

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

	// Plan
	planInputBuilder := session.newPlanInputBuilder(connection, bundleLoader, recoveredRuns, services)
	planInput, _, err := planInputBuilder.BuildDownInput(ctx, request, stackRecords)
	if err != nil {
		return nil, err
	}
	downPlan, err := planner.PlanDown(planInput)
	if err != nil {
		return nil, err
	}
	return sanitizeValue(downPlan), nil
}
