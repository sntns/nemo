package engine

import (
	"context"

	"github.com/sntns/nemo/next/internal/planner"
	"github.com/sntns/nemo/next/internal/recovery"
	"github.com/sntns/nemo/next/pkg/orchestrator"
	"github.com/sntns/nemo/next/pkg/plan"
	"github.com/sntns/nemo/next/pkg/records"
)

// PlanUp plans an up. It takes no lock and writes nothing. It reads how the runs of a
// killed command ended, and does not save it. Like Up, it first waits for the installers
// that already run for these installations, for the lock timeout at most.
func (e *Engine) PlanUp(ctx context.Context, stack Stack, options UpOptions) (_ *plan.Plan, err error) {
	defer sanitizeError(&err)
	request, err := newUpRequest(options)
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

	// Read the runs that ended after their nemo was killed. With CreateOnly, do not wait for
	// the installers that still run: when Terraform replaces a stack, it plans the new one
	// before it destroys the former one, and these installers may belong to the former one.
	// For the same reason, only Up and Apply check that the stack does not exist yet.
	if !request.CreateOnly {
		stackRecords, err = session.waitForRunningInstallers(ctx, connection, bundleLoader, stackRecords, request.Installations)
		if err != nil {
			return nil, err
		}
	}
	recoveredRecords, recoveredRuns, err := session.recoverRunsWithoutLock(ctx, connection, bundleLoader, stackRecords, manifestBundles)
	if err != nil {
		return nil, err
	}
	if request.CreateOnly {
		// The plan does not report the runs of the former stack. It only names the
		// installers that still run. The records stay as they were read: they are nil if
		// there are none.
		recoveredRuns = recovery.RecoveredRuns{RunningInstallers: recoveredRuns.RunningInstallers}
	} else {
		stackRecords = recoveredRecords
	}
	if stackRecords == nil {
		stackRecords = &records.StackRecords{}
	}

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

	// Plan
	planInputBuilder := session.newPlanInputBuilder(connection, bundleLoader, recoveredRuns, services)
	planInput, _, err := planInputBuilder.BuildUpInput(ctx, request, stackRecords, manifestBundles)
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
	return sanitizeValue(upPlan), nil
}
