package engine

import (
	"cmp"

	"github.com/sntns/nemo/pkg/errdefs"
	"github.com/sntns/nemo/pkg/event"
	"github.com/sntns/nemo/pkg/manifest"
	"github.com/sntns/nemo/pkg/plan"
	"github.com/sntns/nemo/pkg/records"
)

// UpOptions are the options of PlanUp and Up. The fields that are also in plan.Request
// are described there.
type UpOptions struct {
	// Events receives the events of this call. If it is nil, they go to the sink of the
	// engine.
	Events            event.Sink
	Installations     []string
	Policy            plan.Policy
	CallerInputs      manifest.CallerInputs
	ForceRecreate     []string
	CreateOnly        bool
	PreviousTargetIDs []records.TargetID
	// CheckStatuses runs io.cnab.status on the installations, to upgrade those that
	// drifted. It needs PolicyOnChange.
	CheckStatuses bool
}

// newUpRequest checks the options of an up, and returns the request of its plan.
func newUpRequest(options UpOptions) (plan.Request, error) {
	policy := cmp.Or(options.Policy, plan.PolicyConverge)
	if policy != plan.PolicyConverge && policy != plan.PolicyOnChange {
		return plan.Request{}, errdefs.Errorf(errdefs.ErrInvalid, "invalid policy %q", policy)
	}
	if options.CheckStatuses && policy != plan.PolicyOnChange {
		return plan.Request{}, errdefs.Errorf(errdefs.ErrInvalid, "statuses can only be checked with the policy %s: the policy %s upgrades every installation", plan.PolicyOnChange, policy)
	}
	if err := validateInstallationNames(options.Installations); err != nil {
		return plan.Request{}, err
	}
	if err := validateInstallationNames(options.ForceRecreate); err != nil {
		return plan.Request{}, err
	}
	return plan.Request{
		Direction:       plan.DirectionUp,
		Policy:          policy,
		Installations:   options.Installations,
		ForceRecreate:   options.ForceRecreate,
		CreateOnly:      options.CreateOnly,
		PreviousTargets: formatTargetIDs(options.PreviousTargetIDs),
	}, nil
}

func formatTargetIDs(targetIDs []records.TargetID) []string {
	var targetNames []string
	for _, targetID := range targetIDs {
		targetNames = append(targetNames, targetID.String())
	}
	return targetNames
}
