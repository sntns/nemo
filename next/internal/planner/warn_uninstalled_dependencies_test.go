package planner_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/sntns/nemo/next/internal/planner"
	"github.com/sntns/nemo/next/pkg/plan"
	"github.com/sntns/nemo/next/pkg/records"
)

// An installation that stays may need one that the command uninstalls. The plan does it, as
// docker compose does for a service that is named, and says it.
func TestWarnUninstalledDependencies(t *testing.T) {
	const apiWarning = "api: stays installed, but depends on database, which this command uninstalls"
	tests := []struct {
		name             string
		isUp             bool
		changeInput      func(input *planner.Input)
		expectedWarnings []string
	}{
		{
			name: "down of the dependency",
			changeInput: func(input *planner.Input) {
				input.Installations = []string{"database"}
			},
			expectedWarnings: []string{apiWarning},
		},
		{
			name: "down of the dependency, for several installations",
			changeInput: func(input *planner.Input) {
				addDroppedInstallation(input, "registry.example.com/shop/legacy")
				input.Installations = []string{"database"}
				input.Records.Installations["legacy"].Dependencies = map[string]string{"db": "database"}
			},
			expectedWarnings: []string{
				apiWarning,
				"legacy: stays installed, but depends on database, which this command uninstalls",
			},
		},
		{
			name: "down of several dependencies",
			changeInput: func(input *planner.Input) {
				addDroppedInstallation(input, "registry.example.com/shop/legacy")
				input.Installations = []string{"legacy", "database"}
				input.Records.Installations["api"].Dependencies = map[string]string{
					"db":      "database",
					"replica": "database",
					"old":     "legacy",
				}
			},
			expectedWarnings: []string{"api: stays installed, but depends on database and legacy, which this command uninstalls"},
		},
		{
			name: "down of a dependency that only the manifest gives",
			changeInput: func(input *planner.Input) {
				input.Installations = []string{"database"}
				input.Records.Installations["api"].Dependencies = nil
				input.ManifestDependencies = map[string][]string{"api": {"database"}}
			},
			expectedWarnings: []string{apiWarning},
		},
		{
			name: "down of a dependency that is external now",
			changeInput: func(input *planner.Input) {
				input.Installations = []string{"database"}
				input.ExternalInstallations = []string{"database"}
			},
		},
		{
			name: "down of what depends on another installation",
			changeInput: func(input *planner.Input) {
				input.Installations = []string{"api"}
			},
		},
		{
			name: "down of both",
			changeInput: func(input *planner.Input) {
				input.Installations = []string{"api", "database"}
			},
		},
		{
			name: "down of the stack",
		},
		{
			name: "down of a dependency of an installation that is uninstalled already",
			changeInput: func(input *planner.Input) {
				input.Installations = []string{"database"}
				input.Records.Installations["api"].Installed = false
				input.Records.Installations["api"].LastAppliedRun.Action = records.ActionUninstall
			},
		},
		{
			// api is on no target, and another target has a part of the stack: it stays.
			name: "up that drops the dependency of an installation that stays as it is",
			isUp: true,
			changeInput: func(input *planner.Input) {
				input.Desired = nil
				input.Records.Installations["api"].LastAppliedRun.Target = records.TargetID{}
				input.Records.OtherTargets = map[string]*records.TargetRecords{
					otherTarget.String(): {
						Installations: map[string]*records.Installation{
							"web": newInstallationOnTarget(otherTarget),
						},
					},
				}
			},
			expectedWarnings: []string{apiWarning},
		},
		{
			name: "up after the dependency became external",
			isUp: true,
			changeInput: func(input *planner.Input) {
				input.Policy = plan.PolicyOnChange
				input.Desired[0].External = true
				input.ExternalInstallations = []string{"database"}
			},
		},
		{
			name: "up that upgrades an installation without its former dependency",
			isUp: true,
			changeInput: func(input *planner.Input) {
				input.Desired = input.Desired[1:]
				input.Desired[0].Dependencies = nil
				input.Desired[0].DependencySources = nil
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			input := newShopInput(plan.PolicyConverge)
			if !tc.isUp {
				input.Direction = plan.DirectionDown
				input.Desired = nil
			}
			if tc.changeInput != nil {
				tc.changeInput(&input)
			}

			planStack := planner.PlanDown
			if tc.isUp {
				planStack = planner.PlanUp
			}
			stackPlan, err := planStack(input)
			if err != nil {
				t.Fatal(err)
			}

			var warnings []string
			for _, warning := range stackPlan.Warnings {
				if strings.Contains(warning.Summary, "depends on") {
					warnings = append(warnings, warning.Error())
				}
			}
			if !slices.Equal(warnings, tc.expectedWarnings) {
				t.Errorf("expected warnings %q, got %q", tc.expectedWarnings, warnings)
			}
		})
	}
}

func newInstallationOnTarget(targetID records.TargetID) *records.Installation {
	installation := newRecordedInstallation(newBundleRef("registry.example.com/shop/web", "1.0.0", 'w'), nil, nil)
	installation.LastAppliedRun.Target = targetID
	return installation
}
