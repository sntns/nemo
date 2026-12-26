package engine

import (
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/manifest"
	"github.com/sntns/nemo/next/pkg/plan"
	"github.com/sntns/nemo/next/pkg/records"
)

// DownOptions are the options of PlanDown and Down. The fields that are also in
// plan.Request are described there.
type DownOptions struct {
	// Events receives the events of this call. If it is nil, they go to the sink of the
	// engine.
	Events           event.Sink
	Installations    []string
	CallerInputs     manifest.CallerInputs
	RemoveVolumes    bool
	RemoveImages     bool
	PreviousTargetID records.TargetID
}

// newDownRequest checks the options of a down, and returns the request of its plan.
func newDownRequest(options DownOptions) (plan.Request, error) {
	if err := validateInstallationNames(options.Installations); err != nil {
		return plan.Request{}, err
	}
	return plan.Request{
		Direction:      plan.DirectionDown,
		Policy:         plan.PolicyConverge,
		Installations:  options.Installations,
		RemoveVolumes:  options.RemoveVolumes,
		RemoveImages:   options.RemoveImages,
		PreviousTarget: options.PreviousTargetID.String(),
	}, nil
}
