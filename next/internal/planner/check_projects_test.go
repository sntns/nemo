package planner_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/sntns/nemo/next/internal/planner"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/plan"
	"github.com/sntns/nemo/next/pkg/records"
	"github.com/sntns/nemo/next/pkg/status"
)

// What gill refuses matters only for an installation that this up changes.
func TestPlanUpProjectErrors(t *testing.T) {
	const refusal = "api: services.api.privileged: not supported by Swarm"
	tests := []struct {
		name          string
		changeInput   func(input *planner.Input)
		expectedError string
	}{
		{
			name:        "nothing changed",
			changeInput: func(*planner.Input) {},
		},
		{
			name: "installed for the first time",
			changeInput: func(input *planner.Input) {
				delete(input.Records.Installations, "api")
			},
			expectedError: refusal,
		},
		{
			name: "another parameter",
			changeInput: func(input *planner.Input) {
				input.Desired[1].Parameters["log-level"] = records.NewPlainInput("debug")
			},
			expectedError: refusal,
		},
		{
			name: "another version of the bundle",
			changeInput: func(input *planner.Input) {
				input.Desired[1].Bundle = newBundleRef("registry.example.com/shop/api", "1.5.0", 'b')
			},
			expectedError: refusal,
		},
		{
			name: "only the network that it uses is created again",
			changeInput: func(input *planner.Input) {
				addNetwork(input)
				input.Records.Installations["api"].Inputs.ObjectIDs = map[string]string{"network:shop_default": "id-0"}
			},
		},
		{
			name: "only another installation changes",
			changeInput: func(input *planner.Input) {
				input.Desired[0].Bundle = newBundleRef("registry.example.com/shop/database", "16.3.0", 'e')
			},
		},
		{
			name: "nothing changed since a run that failed",
			changeInput: func(input *planner.Input) {
				input.Records.Installations["api"].LastAppliedRun.Status = records.Failed
			},
		},
		{
			name: "containers that must be created again",
			changeInput: func(input *planner.Input) {
				input.ForceRecreate = []string{"api"}
			},
		},
		{
			name: "containers that must be created again with another parameter",
			changeInput: func(input *planner.Input) {
				input.ForceRecreate = []string{"api"}
				input.Records.Installations["api"].LastAppliedRun.Status = records.Failed
				input.Desired[1].Parameters["log-level"] = records.NewPlainInput("debug")
			},
			expectedError: refusal,
		},
		{
			name: "services that are not as they should be",
			changeInput: func(input *planner.Input) {
				input.Statuses["api"] = status.Result{State: status.Failed}
			},
		},
		{
			name: "the first install failed",
			changeInput: func(input *planner.Input) {
				api := input.Records.Installations["api"]
				api.LastAppliedRun.Action = "install"
				api.LastAppliedRun.Status = records.Failed
				api.Installed = false
			},
			expectedError: refusal,
		},
		{
			// The value that was checked is the one of the last run of database.
			name: "a parameter is the output of an installation that runs first",
			changeInput: func(input *planner.Input) {
				input.Desired[0].Bundle = newBundleRef("registry.example.com/shop/database", "17.0.0", 'e')
				input.Desired[1].Bundle = newBundleRef("registry.example.com/shop/api", "2.0.0", 'b')
			},
		},
		{
			name: "a parameter is an output that depends on an installation that runs first",
			changeInput: func(input *planner.Input) {
				vault := newBundleRef("registry.example.com/shop/vault", "1.0.0", 'v')
				input.Desired = append(input.Desired, planner.DesiredInstallation{Name: "vault", IsBuiltByNemo: true, Bundle: vault})
				input.Desired[0].Dependencies = map[string]string{"vault": "vault"}
				input.Desired[0].DependencySources = map[string]string{"password": "vault"}
				input.Records.Installations["database"].Dependencies = map[string]string{"vault": "vault"}
				input.Desired[1].Bundle = newBundleRef("registry.example.com/shop/api", "2.0.0", 'b')
			},
		},
	}
	for _, policy := range []plan.Policy{plan.PolicyConverge, plan.PolicyOnChange} {
		for _, tc := range tests {
			t.Run(string(policy)+"/"+tc.name, func(t *testing.T) {
				input := newShopInput(policy)
				input.Desired[1].ProjectErrors = []string{"services.api.privileged: not supported by Swarm"}
				tc.changeInput(&input)

				_, err := planner.PlanUp(input)

				if tc.expectedError == "" {
					if err != nil {
						t.Errorf("expected no error, got %v", err)
					}
					return
				}
				if !errors.Is(err, errdefs.ErrInvalid) || err.Error() != tc.expectedError {
					t.Errorf("expected the error %q, got %v", tc.expectedError, err)
				}
			})
		}
	}
}

// An installation that is new takes an output of two that take one of each other.
func TestPlanUpProjectErrorsInCycle(t *testing.T) {
	input := newShopInput(plan.PolicyConverge)
	input.Desired[0].Dependencies = map[string]string{"api": "api"}
	input.Desired[0].DependencySources = map[string]string{"api-url": "api"}
	input.Desired = append(input.Desired, planner.DesiredInstallation{
		Name:              "web",
		IsBuiltByNemo:     true,
		Bundle:            newBundleRef("registry.example.com/shop/web", "1.4.0", 'w'),
		Dependencies:      map[string]string{"api": "api"},
		DependencySources: map[string]string{"api-url": "api"},
	})

	_, err := planner.PlanUp(input)

	if err == nil || !strings.Contains(err.Error(), "dependency cycle") {
		t.Errorf("expected a dependency cycle, got %v", err)
	}
}
