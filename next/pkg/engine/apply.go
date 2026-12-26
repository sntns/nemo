package engine

import (
	"context"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/manifest"
	"github.com/sntns/nemo/next/pkg/plan"
)

// ApplyOptions are the options of Apply. The plan has everything that the caller asked
// for, except the secrets: CallerInputs gives them again.
type ApplyOptions struct {
	// Events receives the events of this call. If it is nil, they go to the sink of the
	// engine.
	Events       event.Sink
	CallerInputs manifest.CallerInputs
}

// Apply runs a plan that PlanUp or PlanDown returned. It returns an error if the records
// or the target are not those of the plan any more. It plans again under the lock, with
// the bundles and the statuses of the plan, and returns an error if the new plan does
// something else.
func (e *Engine) Apply(ctx context.Context, stack Stack, reviewedPlan *plan.Plan, options ApplyOptions) (_ *Result, err error) {
	defer sanitizeError(&err)
	if reviewedPlan.SchemaVersion != plan.SchemaVersion {
		return nil, errdefs.Errorf(errdefs.ErrInvalid, "the plan has schema version %d, but this version of nemo only supports %d", reviewedPlan.SchemaVersion, plan.SchemaVersion)
	}
	if reviewedPlan.Stack != stack.name() {
		return nil, errdefs.Errorf(errdefs.ErrInvalid, "the plan of stack %s cannot be applied to stack %s", reviewedPlan.Stack, stack.name())
	}
	if reviewedPlan.Direction != plan.DirectionUp && reviewedPlan.Direction != plan.DirectionDown {
		return nil, errdefs.Errorf(errdefs.ErrInvalid, "invalid direction %q in the plan", reviewedPlan.Direction)
	}
	if reviewedPlan.Policy != plan.PolicyConverge && reviewedPlan.Policy != plan.PolicyOnChange {
		return nil, errdefs.Errorf(errdefs.ErrInvalid, "invalid policy %q in the plan", reviewedPlan.Policy)
	}
	if err := validateInstallationNames(reviewedPlan.Installations); err != nil {
		return nil, err
	}
	if err := validateInstallationNames(reviewedPlan.ForceRecreate); err != nil {
		return nil, err
	}

	if reviewedPlan.Direction == plan.DirectionDown {
		return e.applyDownPlan(ctx, stack, reviewedPlan, options)
	}
	return e.applyUpPlan(ctx, stack, reviewedPlan, options)
}
