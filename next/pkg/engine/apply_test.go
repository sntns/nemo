package engine

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/manifest"
	"github.com/sntns/nemo/next/pkg/plan"
	"github.com/sntns/nemo/next/pkg/records"
	"github.com/sntns/nemo/next/pkg/records/memory"
)

// A refused apply leaves the run object of a killed command too: Terraform does not save
// the records of an apply that is refused.
func TestApplyRefusedPlan(t *testing.T) {
	tests := []struct {
		name            string
		change          func(world *fakeWorld, reviewedPlan *plan.Plan)
		expectedError   error
		expectedMessage string
	}{
		{
			name: "plan of something else",
			change: func(_ *fakeWorld, reviewedPlan *plan.Plan) {
				reviewedPlan.Nodes = slices.DeleteFunc(reviewedPlan.Nodes, func(node plan.Node) bool {
					return node.Name == "api"
				})
			},
			expectedError:   errdefs.ErrConflict,
			expectedMessage: "changed since the plan was made",
		},
		{
			name: "changed input",
			change: func(world *fakeWorld, _ *plan.Plan) {
				world.engine.plugins.ValueStore = newConstantSources("debug")
			},
			expectedError:   errdefs.ErrConflict,
			expectedMessage: "the parameters of api changed",
		},
		{
			name: "plan of another stack",
			change: func(_ *fakeWorld, reviewedPlan *plan.Plan) {
				reviewedPlan.Stack = "blog"
			},
			expectedError:   errdefs.ErrInvalid,
			expectedMessage: "the plan of stack blog cannot be applied to stack shop",
		},
		{
			name: "plan of another nemo",
			change: func(_ *fakeWorld, reviewedPlan *plan.Plan) {
				reviewedPlan.SchemaVersion++
			},
			expectedError:   errdefs.ErrInvalid,
			expectedMessage: "this version of nemo only supports",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// Given an installed stack, with the run object of a killed command
			world := newFakeWorld(t)
			world.engine.plugins.ValueStore = newConstantSources("info")
			shop := Stack{
				Manifest:       decodeManifest(t, shopManifest),
				RecordsBackend: memory.New(nil),
			}
			shop.Manifest.Installations[1].Parameters["log-level"] = manifest.NewSourceValue("env", "LOG_LEVEL")
			_, err := world.engine.Up(t.Context(), shop, UpOptions{})
			if err != nil {
				t.Fatal(err)
			}
			addRunObject(world, "api", "01KILLED", "upgrade", driver.StateExited, driver.Exit{})
			reviewedPlan, err := world.engine.PlanUp(t.Context(), shop, UpOptions{})
			if err != nil {
				t.Fatal(err)
			}
			tc.change(world, reviewedPlan)
			actionCount := len(world.listActions())
			callCount := len(world.target.Calls())
			runObjectsBefore, err := world.driver.List(t.Context(), "shop", testTargetID)
			if err != nil {
				t.Fatal(err)
			}

			// When its plan is applied
			_, err = world.engine.Apply(t.Context(), shop, reviewedPlan, ApplyOptions{})

			// Then it is refused, and nothing changed
			if !errors.Is(err, tc.expectedError) {
				t.Fatalf("expected the error %v, got %v", tc.expectedError, err)
			}
			if !strings.Contains(err.Error(), tc.expectedMessage) {
				t.Errorf("expected the message %q, got %v", tc.expectedMessage, err)
			}
			if got := world.listActions()[actionCount:]; len(got) > 0 {
				t.Errorf("expected no installer run, got %v", got)
			}
			if got := world.target.Calls()[callCount:]; len(got) > 0 {
				t.Errorf("expected the target unchanged, got %v", got)
			}
			runObjectsAfter, err := world.driver.List(t.Context(), "shop", testTargetID)
			if err != nil {
				t.Fatal(err)
			}
			if len(runObjectsAfter) != len(runObjectsBefore) {
				t.Errorf("expected the run objects %+v, got %+v", runObjectsBefore, runObjectsAfter)
			}
		})
	}
}

func TestApplyAfterStackChanged(t *testing.T) {
	tests := []struct {
		name            string
		changeStack     func(t *testing.T, world *fakeWorld, shop Stack)
		expectedMessage string
	}{
		{
			name: "another command ran",
			changeStack: func(t *testing.T, world *fakeWorld, shop Stack) {
				_, err := world.engine.Up(t.Context(), shop, UpOptions{})
				if err != nil {
					t.Fatal(err)
				}
			},
			expectedMessage: "stack shop changed since the plan was made: the serial of the records is",
		},
		{
			name: "another target",
			changeStack: func(_ *testing.T, world *fakeWorld, _ Stack) {
				replaceTarget(world, records.TargetID{Kind: "swarm", ID: "p7q1"})
			},
			expectedMessage: "stack shop changed since the plan was made: the target is swarm p7q1 instead of swarm k2x9",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			world := newFakeWorld(t)
			shop, reviewedPlan := installAndPlan(t, world, memory.New(nil))
			tc.changeStack(t, world, shop)
			actionCount := len(world.listActions())

			_, err := world.engine.Apply(t.Context(), shop, reviewedPlan, ApplyOptions{})
			if !errors.Is(err, errdefs.ErrConflict) {
				t.Fatalf("expected ErrConflict, got %v", err)
			}
			if !strings.Contains(err.Error(), tc.expectedMessage) {
				t.Errorf("expected the message %q, got %v", tc.expectedMessage, err)
			}
			if got := world.listActions()[actionCount:]; len(got) > 0 {
				t.Errorf("expected no installer run, got %v", got)
			}
		})
	}
}

// The tag of a bundle may move between the plan and its apply.
func TestApplyInstallsReviewedBundle(t *testing.T) {
	tests := []struct {
		name   string
		policy plan.Policy
	}{
		{
			name:   "plan that upgrades",
			policy: plan.PolicyConverge,
		},
		{
			name:   "plan without a change",
			policy: plan.PolicyOnChange,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// Given a reviewed plan, and a bundle pushed since under the same tag
			world := newFakeWorld(t)
			shop := Stack{
				Manifest:       decodeManifest(t, manifestWithoutAPI),
				RecordsBackend: memory.New(nil),
			}
			_, err := world.engine.Up(t.Context(), shop, UpOptions{})
			if err != nil {
				t.Fatal(err)
			}
			reviewedPlan, err := world.engine.PlanUp(t.Context(), shop, UpOptions{Policy: tc.policy})
			if err != nil {
				t.Fatal(err)
			}
			world.bundles.pushBundle(t, "database", "16.2.0", map[string]any{
				"description": "pushed again under the same version",
			})

			// When the plan is applied
			_, err = world.engine.Apply(t.Context(), shop, reviewedPlan, ApplyOptions{})
			if err != nil {
				t.Fatal(err)
			}

			// Then the bundle that was reviewed is installed
			stackRecords, _, err := world.engine.GetRecords(t.Context(), shop)
			if err != nil {
				t.Fatal(err)
			}
			installedDigest := stackRecords.Installations["database"].Bundle.Digest
			reviewedDigest := reviewedPlan.Pins["database"].BundleDigest
			if installedDigest != reviewedDigest {
				t.Errorf("expected the reviewed bundle %s, got %s", reviewedDigest, installedDigest)
			}
		})
	}
}

// The records have a text with an escape sequence. The plan that a person reads has it
// no more, and the plan that is made again under the lock has it: they are the same plan.
func TestApplyPlanWithEscapeSequence(t *testing.T) {
	tests := []struct {
		name     string
		exitCode int
	}{
		{
			name:     "installer that succeeds",
			exitCode: 0,
		},
		{
			name:     "installer that fails",
			exitCode: 1,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// Given an installation that the manifest does not list, whose version is unsafe
			world := newFakeWorld(t)
			world.bundles.pushBundle(t, "legacy", "1.0.0", map[string]any{})
			world.driver.RegisterProgram("registry.example.com/shop/legacy:1.0.0-installer", func(context.Context, driver.Operation, event.Sink) driver.Exit {
				return driver.Exit{Code: tc.exitCode}
			})
			shop := Stack{
				Manifest:       decodeManifest(t, shopManifest),
				RecordsBackend: memory.New(nil),
			}
			_, err := world.engine.Up(t.Context(), shop, UpOptions{})
			if err != nil {
				t.Fatal(err)
			}
			legacyBundle := world.bundles.bundles["docker://registry.example.com/shop/legacy:1.0.0"]
			changeStackRecords(t, world, shop, func(stackRecords *records.StackRecords) {
				stackRecords.Bundles[legacyBundle.Digest] = legacyBundle.JSON
				stackRecords.Installations["legacy"] = &records.Installation{
					Bundle: records.BundleRef{
						Address:         legacyBundle.Address,
						Repository:      legacyBundle.Repository,
						Version:         "1.0.0\x1b[2J",
						Digest:          legacyBundle.Digest,
						ContractVersion: legacyBundle.ContractVersion,
					},
					LastAppliedRun: records.Run{
						ID:     "01OLD",
						Action: "install",
						Status: records.Succeeded,
						Target: testTargetID,
					},
					Installed: true,
				}
			})

			// When a plan is made and applied
			reviewedPlan, err := world.engine.PlanUp(t.Context(), shop, UpOptions{})
			if err != nil {
				t.Fatal(err)
			}
			result, err := world.engine.Apply(t.Context(), shop, reviewedPlan, ApplyOptions{})

			// Then it runs, and the escape sequence does not go out
			var applyError *ApplyError
			hasApplyError := errors.As(err, &applyError)
			expectedFailure := tc.exitCode != 0
			if hasApplyError != expectedFailure {
				t.Fatalf("expected an apply error: %t, got %v", expectedFailure, err)
			}
			if got := world.listActions(); !slices.Contains(got, "uninstall legacy") {
				t.Fatalf("expected uninstall legacy, got %v", got)
			}
			checkNoEscapeSequence(t, "result", result)
			if hasApplyError {
				checkNoEscapeSequence(t, "error", applyError.Result)
			}
		})
	}
}
