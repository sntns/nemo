package planner_test

import (
	"slices"
	"testing"

	"github.com/sntns/nemo/next/internal/planner"
	"github.com/sntns/nemo/next/pkg/plan"
	"github.com/sntns/nemo/next/pkg/records"
)

func TestListInstallationsToCheck(t *testing.T) {
	// Given a stack whose api must not be asked for its status.
	tests := map[string]func(input *planner.Input){
		"an input changed": func(input *planner.Input) {
			input.Desired[1].Parameters["log-level"] = records.NewPlainInput("debug")
		},
		"the last run failed": func(input *planner.Input) {
			input.Records.Installations["api"].LastAppliedRun.Status = records.Failed
		},
		"the bundle has no status action": func(input *planner.Input) {
			input.Records.Installations["api"].Bundle.HasStatusAction = false
		},
		"it is on another target": func(input *planner.Input) {
			input.Records.Installations["api"].LastAppliedRun.Target = otherTarget
			input.Records.SelectTarget(thisTarget)
		},
	}
	for name, changeInput := range tests {
		t.Run(name, func(t *testing.T) {
			input := newShopInput(plan.PolicyOnChange)
			changeInput(&input)

			installationNames := planner.ListInstallationsToCheck(input.Desired, input.Records)

			if !slices.Equal(installationNames, []string{"database"}) {
				t.Errorf("expected database, got %v", installationNames)
			}
		})
	}
}
