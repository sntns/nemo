package engine

import (
	"github.com/sntns/nemo/pkg/event"
	"github.com/sntns/nemo/pkg/manifest"
	"github.com/sntns/nemo/pkg/plan"
	"github.com/sntns/nemo/pkg/records"
)

// DownOptions are the options of PlanDown and Down. The fields that are also in
// plan.Request are described there.
type DownOptions struct {
	// Events receives the events of this call. If it is nil, they go to the sink of the
	// engine.
	Events            event.Sink
	Installations     []string
	CallerInputs      manifest.CallerInputs
	RemoveVolumes     bool
	RemoveImages      bool
	PreviousTargetIDs []records.TargetID
	// RequiredTarget is the name of a target, such as "swarm:k2x9" or its first characters.
	// The down is refused if the manifest leads to another one. It is optional.
	RequiredTarget string
}

// newDownRequest checks the options of a down, and returns the request of its plan.
func newDownRequest(options DownOptions) (plan.Request, error) {
	if err := validateInstallationNames(options.Installations); err != nil {
		return plan.Request{}, err
	}
	return plan.Request{
		Direction:       plan.DirectionDown,
		Policy:          plan.PolicyConverge,
		Installations:   options.Installations,
		RemoveVolumes:   options.RemoveVolumes,
		RemoveImages:    options.RemoveImages,
		PreviousTargets: formatTargetIDs(options.PreviousTargetIDs),
	}, nil
}
