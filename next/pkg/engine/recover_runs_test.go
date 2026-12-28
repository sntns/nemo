package engine

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/manifest"
	"github.com/sntns/nemo/next/pkg/orchestrator"
	"github.com/sntns/nemo/next/pkg/orchestrator/orchestratortest"
	"github.com/sntns/nemo/next/pkg/plan"
	"github.com/sntns/nemo/next/pkg/plan/plantest"
	"github.com/sntns/nemo/next/pkg/records"
	"github.com/sntns/nemo/next/pkg/records/memory"
)

// A plan takes no lock and writes nothing. The run object that it reads is the only copy of
// how the run ended: it stays for the command that records it. It may also be the one of an
// up that runs now, and that has not read its outputs yet.
func TestPlanUpKeepsTheRunObjectOfAKilledRun(t *testing.T) {
	tests := []struct {
		name         string
		recordsStore records.Store
		// isRecorded is true if the records have the run as pending.
		isRecorded bool
	}{
		{
			name:         "run that the records do not have",
			recordsStore: memory.New(nil),
		},
		{
			name:       "run that the records of the home have as pending",
			isRecorded: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// Given an upgrade whose nemo was killed
			world := newKeeperWorld(t)
			stack := newKeeperStack(t, "1.0.0", tc.recordsStore)
			if _, err := world.engine.Up(t.Context(), stack, UpOptions{}); err != nil {
				t.Fatal(err)
			}
			if tc.isRecorded {
				recordsStore, _, err := world.engine.openRecords(stack)
				if err != nil {
					t.Fatal(err)
				}
				recordKilledRun(t, world.fakeWorld, recordsStore, "keeper", "1.0.0", "01KILLED", "upgrade")
			}
			world.addKilledRun("01KILLED", "upgrade")
			runObjects, err := world.driver.List(t.Context(), "shop", testTargetID)
			if err != nil {
				t.Fatal(err)
			}

			// When an up is planned
			if _, err := world.engine.PlanUp(t.Context(), stack, UpOptions{}); err != nil {
				t.Fatal(err)
			}

			// Then the run object is still there, and the next up starts from its state
			runObjectsAfterPlan, err := world.driver.List(t.Context(), "shop", testTargetID)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(runObjectsAfterPlan, runObjects) {
				t.Errorf("expected the run objects %+v after the plan, got %+v", runObjects, runObjectsAfterPlan)
			}
			if _, err := world.engine.Up(t.Context(), stack, UpOptions{}); err != nil {
				t.Fatal(err)
			}
			if len(world.staleRuns) > 0 {
				t.Errorf("expected the up to start from the last state, got %v", world.staleRuns)
			}
		})
	}
}

// A terraform apply that is killed saves no records: the next one gets those from before it,
// and finds the run object. It is the same for a home that was lost.
func TestUpAfterKilledTerraformApply(t *testing.T) {
	tests := []struct {
		name         string
		killedAction string
		// hasSavedRecords is true if an apply before the killed one saved its records.
		hasSavedRecords bool
		logLevel        string
	}{
		{
			name:         "first apply",
			killedAction: "install",
			logLevel:     "info",
		},
		{
			name:            "apply of an upgrade",
			killedAction:    "upgrade",
			hasSavedRecords: true,
			logLevel:        "debug",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// Given a killed apply, whose records are lost
			world := newFakeWorld(t)
			recordsStore := memory.New(nil)
			firstStack := Stack{Manifest: decodeManifest(t, shopManifest), Records: recordsStore}
			if _, err := world.engine.Up(t.Context(), firstStack, UpOptions{Policy: plan.PolicyOnChange}); err != nil {
				t.Fatal(err)
			}
			var savedRecords []byte
			if tc.hasSavedRecords {
				savedRecords = recordsStore.Document()
			}
			addRunObject(world, "api", "01KILLED", tc.killedAction, driver.StateExited, driver.Exit{})

			// When the apply runs again, then each attempt succeeds, from the same saved records
			nextManifest := decodeManifest(t, shopManifest)
			nextManifest.Installations[1].Parameters["log-level"] = manifest.NewLiteralValue(tc.logLevel)
			for attempt := 1; attempt <= 2; attempt++ {
				nextStack := Stack{Manifest: nextManifest, Records: memory.New(savedRecords)}
				if _, err := world.engine.Up(t.Context(), nextStack, UpOptions{Policy: plan.PolicyOnChange}); err != nil {
					t.Fatalf("attempt %d: %v; run objects left: %v", attempt, err, world.listRunObjectActions(t))
				}
			}
		})
	}
}

// Nothing changed for api, and its run object is still read and removed.
func TestUpOnChangeRemovesTheRunObjectOfAKilledRun(t *testing.T) {
	world := newFakeWorld(t)
	shop := Stack{Manifest: decodeManifest(t, shopManifest)}
	if _, err := world.engine.Up(t.Context(), shop, UpOptions{Policy: plan.PolicyOnChange}); err != nil {
		t.Fatal(err)
	}
	addRunObject(world, "api", "01KILLED", "upgrade", driver.StateExited, driver.Exit{})

	if _, err := world.engine.Up(t.Context(), shop, UpOptions{Policy: plan.PolicyOnChange}); err != nil {
		t.Fatal(err)
	}
	if runObjectActions := world.listRunObjectActions(t); len(runObjectActions) != 0 {
		t.Errorf("expected no run object left, got %v", runObjectActions)
	}
}

// Some installers refuse to install twice: a database cannot be created again. The end of
// the killed install is read before the up is planned.
func TestUpAfterKilledFirstInstallDoesNotInstallAgain(t *testing.T) {
	// Given a database that is installed, and records that have its install as pending
	world := newFakeWorld(t)
	shop := Stack{Manifest: decodeManifest(t, shopManifest)}
	exit := driver.Exit{Outputs: map[string][]byte{"url": []byte("postgres://shop_database:5432")}}
	world.driver.RegisterProgram("registry.example.com/shop/database:16.2.0-installer", func(_ context.Context, operation driver.Operation, _ event.Sink) driver.Exit {
		if operation.Action == "install" {
			return driver.Exit{Code: 1, Message: "cannot re-use a name that is still in use"}
		}
		return exit
	})
	recordsStore, _, err := world.engine.openRecords(shop)
	if err != nil {
		t.Fatal(err)
	}
	recordKilledRun(t, world, recordsStore, "database", "16.2.0", "01KILLED", "install")
	addRunObject(world, "database", "01KILLED", "install", driver.StateExited, exit)

	// When the stack goes up
	_, err = world.engine.Up(t.Context(), shop, UpOptions{})

	// Then the database is not installed again
	if err != nil {
		t.Errorf("expected the up to succeed, got %v", err)
	}
	if actions := world.listActions(); slices.Contains(actions, "install database") {
		t.Errorf("expected no install of database, got %v", actions)
	}
}

// The first run of an installation was killed, and its end is read by the next up. The
// installers of this test refuse to install what is installed.
func TestUpAfterKilledFirstRun(t *testing.T) {
	const stackManifest = `
schemaVersion: 1
name: shop
target:
  orchestrator: swarm
remote: docker://registry.example.com/shop/{{.Component}}:{{.Version}}
installations:
  - name: a
    bundle:
      version: 1.0.0
`
	tests := []struct {
		name         string
		killedAction string
		exit         driver.Exit
		// deployed is what the killed run left of the installation, if anything.
		deployed    string
		expectedRun string
	}{
		{
			name:         "install that succeeded",
			killedAction: "install",
			deployed:     "1.0.0 small",
			expectedRun:  "upgrade a 1.0.0",
		},
		{
			name:         "install that failed",
			killedAction: "install",
			exit:         driver.Exit{Code: 1, Message: "no"},
			deployed:     "half",
			expectedRun:  "install a 1.0.0",
		},
		{
			name:         "upgrade that failed",
			killedAction: "upgrade",
			exit:         driver.Exit{Code: 1, Message: "no"},
			deployed:     "1.0.0 small",
			expectedRun:  "upgrade a 1.0.0",
		},
		{
			name:         "install that never started",
			killedAction: "install",
			exit: driver.Exit{
				Code:         -1,
				Message:      "the installer never started",
				NeverStarted: true,
			},
			expectedRun: "install a 1.0.0",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			world := newStrictWorld(t)
			if tc.deployed != "" {
				world.deployed["a"] = tc.deployed
			}
			addRunObject(world.fakeWorld, "a", "01KILLED", tc.killedAction, driver.StateExited, tc.exit)

			// The second up has nothing to do
			for range 2 {
				_, err := world.engine.Up(t.Context(), Stack{Manifest: decodeManifest(t, stackManifest)}, UpOptions{Policy: plan.PolicyOnChange})
				if err != nil {
					t.Fatal(err)
				}
			}

			if !slices.Equal(world.installerActions, []string{tc.expectedRun}) {
				t.Errorf("expected the only run %q, got %q", tc.expectedRun, world.installerActions)
			}
			if len(world.wrongActions) > 0 {
				t.Errorf("expected no run that its installer refuses, got %q", world.wrongActions)
			}
		})
	}
}

// With history: 1, the records forget a run at the next one. Its run object is not taken for
// one that they never had.
func TestUpAfterKilledRunThatTheHistoryForgot(t *testing.T) {
	const stackManifest = `
schemaVersion: 1
name: shop
history: 1
target:
  orchestrator: swarm
remote: docker://registry.example.com/shop/{{.Component}}:{{.Version}}
installations:
  - name: a
    bundle:
      version: 1.0.0
`
	world := newStrictWorld(t)
	addRunObject(world.fakeWorld, "a", "01KILLED", "install", driver.StateExited, driver.Exit{})
	world.deployed["a"] = "1.0.0 "
	recordsStore := memory.New(nil)

	for range 2 {
		_, err := world.engine.Up(t.Context(), Stack{Manifest: decodeManifest(t, stackManifest), Records: recordsStore}, UpOptions{})
		if err != nil {
			t.Fatal(err)
		}
	}

	if expected := []string{"upgrade a 1.0.0", "upgrade a 1.0.0"}; !slices.Equal(world.installerActions, expected) {
		t.Errorf("expected the runs %q, got %q", expected, world.installerActions)
	}
	if runObjectActions := world.listRunObjectActions(t); !slices.Equal(runObjectActions, []string{"upgrade a"}) {
		t.Errorf("expected the run object of the last upgrade, got %q", runObjectActions)
	}
}

// The upgrade to 2.0.0 was killed before its installer started: 1.0.0 is still what is
// installed, and its installer is the one that a down runs.
func TestDownAfterUpgradeKilledBeforeItsInstallerStarted(t *testing.T) {
	// Given keeper 1.0.0, and a pending upgrade to 2.0.0
	world := newKeeperWorld(t)
	recordsStore := memory.New(nil)
	if _, err := world.engine.Up(t.Context(), newKeeperStack(t, "1.0.0", recordsStore), UpOptions{}); err != nil {
		t.Fatal(err)
	}
	recordKilledRun(t, world.fakeWorld, recordsStore, "keeper", "2.0.0", "01KILLED", "upgrade")
	runCountBefore := len(world.driver.Operations())

	// When the stack goes down
	if _, err := world.engine.Down(t.Context(), newKeeperStack(t, "1.0.0", recordsStore), DownOptions{}); err != nil {
		t.Fatal(err)
	}

	// Then only the uninstall of 1.0.0 runs
	operations := world.driver.Operations()[runCountBefore:]
	if len(operations) != 1 {
		t.Fatalf("expected one run, got %+v", operations)
	}
	if operations[0].Action != "uninstall" {
		t.Errorf("expected an uninstall, got %s", operations[0].Action)
	}
	if expected := "registry.example.com/shop/keeper:1.0.0-installer"; operations[0].Image != expected {
		t.Errorf("expected the installer %s, got %s", expected, operations[0].Image)
	}
}

// Nothing of the killed upgrade to 2.0.0 is left on the target. If its installer had
// started, it may have changed what is installed; if not, nothing changed.
func TestUpAndDownAfterKilledRunWithoutRunObject(t *testing.T) {
	tests := []struct {
		name             string
		installerStarted bool
		expectedNode     string
		expectedNote     string
		expectedMessage  string
		// expectedInstaller is the version whose installer the down runs.
		expectedInstaller string
	}{
		{
			name:              "installer started",
			installerStarted:  true,
			expectedNode:      "installation:keeper upgrade last upgrade failed",
			expectedNote:      "is recorded as failed: the result is lost, because the installer is no longer on the target; outputs lost: tfstate",
			expectedMessage:   "the result is lost, because the installer is no longer on the target; outputs lost: tfstate",
			expectedInstaller: "registry.example.com/shop/keeper:2.0.0-installer",
		},
		{
			name:              "installer not started",
			expectedNode:      "installation:keeper upgrade bundle 1.0.0 → 2.0.0",
			expectedNote:      "did not start its installer, so nothing changed",
			expectedMessage:   "the installer never started",
			expectedInstaller: "registry.example.com/shop/keeper:1.0.0-installer",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// Given keeper 1.0.0, and a killed upgrade to 2.0.0
			world := newKeeperWorld(t)
			recordsStore := memory.New(nil)
			if _, err := world.engine.Up(t.Context(), newKeeperStack(t, "1.0.0", recordsStore), UpOptions{}); err != nil {
				t.Fatal(err)
			}
			recordKilledRun(t, world.fakeWorld, recordsStore, "keeper", "2.0.0", "01KILLED", "upgrade")
			if tc.installerStarted {
				changeStackRecords(t, world.fakeWorld, newKeeperStack(t, "2.0.0", recordsStore), func(stackRecords *records.StackRecords) {
					stackRecords.Installations["keeper"].PendingRun.InstallerStarted = true
				})
			}

			// When an up is planned, then it says what became of the run
			upPlan, err := world.engine.PlanUp(t.Context(), newKeeperStack(t, "2.0.0", recordsStore), UpOptions{Policy: plan.PolicyOnChange})
			if err != nil {
				t.Fatal(err)
			}
			if got := plantest.FormatNodes(upPlan); !slices.Equal(got, []string{tc.expectedNode}) {
				t.Errorf("expected the plan %q, got %q", tc.expectedNode, got)
			}
			if len(upPlan.Notes) != 1 {
				t.Errorf("expected one note, got %v", upPlan.Notes)
			} else if !strings.Contains(upPlan.Notes[0].Summary, tc.expectedNote) {
				t.Errorf("expected the note %q, got %q", tc.expectedNote, upPlan.Notes[0].Summary)
			}

			// When the stack goes down, then the installer of what is installed runs
			if _, err := world.engine.Down(t.Context(), newKeeperStack(t, "2.0.0", recordsStore), DownOptions{}); err != nil {
				t.Fatal(err)
			}
			if run := findRun(t, world.fakeWorld, recordsStore, "keeper", "01KILLED"); run.Message != tc.expectedMessage {
				t.Errorf("expected the message %q in the records, got %+v", tc.expectedMessage, run)
			}
			operations := world.driver.Operations()
			if image := operations[len(operations)-1].Image; image != tc.expectedInstaller {
				t.Errorf("expected the installer %s, got %s", tc.expectedInstaller, image)
			}
		})
	}
}

// The installer of typo never started: nothing of it is installed, and there is nothing to
// uninstall. It leaves the records with the command that no longer wants it.
func TestInstallationThatNeverStartedLeavesTheRecords(t *testing.T) {
	const manifestWithTypo = manifestWithoutAPI + `
  - name: typo
    bundle:
      version: 1.0.0
`
	tests := []struct {
		name   string
		remove func(ctx context.Context, engine *Engine, recordsStore records.Store) error
	}{
		{
			name: "up without it",
			remove: func(ctx context.Context, engine *Engine, recordsStore records.Store) error {
				_, err := engine.Up(ctx, Stack{Manifest: decodeManifest(t, manifestWithoutAPI), Records: recordsStore}, UpOptions{})
				return err
			},
		},
		{
			name: "down",
			remove: func(ctx context.Context, engine *Engine, recordsStore records.Store) error {
				_, err := engine.Down(ctx, Stack{Manifest: decodeManifest(t, manifestWithTypo), Records: recordsStore}, DownOptions{})
				return err
			},
		},
		{
			name: "down of it alone",
			remove: func(ctx context.Context, engine *Engine, recordsStore records.Store) error {
				_, err := engine.Down(ctx, Stack{Manifest: decodeManifest(t, manifestWithTypo), Records: recordsStore}, DownOptions{Installations: []string{"typo"}})
				return err
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// Given an installation whose installer image is nowhere
			world := newFakeWorld(t)
			world.bundles.pushBundle(t, "typo", "1.0.0", map[string]any{})
			stack := Stack{Manifest: decodeManifest(t, manifestWithTypo), Records: memory.New(nil)}
			if _, err := world.engine.Up(t.Context(), stack, UpOptions{}); err == nil {
				t.Fatal("expected an error: the installer image of typo does not exist")
			}
			stackRecords, _, err := world.engine.GetRecords(t.Context(), stack)
			if err != nil {
				t.Fatal(err)
			}
			if lastRun := stackRecords.Installations["typo"].LastRun(); lastRun.Status != records.Failed {
				t.Fatalf("expected its install recorded failed, got %+v", lastRun)
			}

			// When a command no longer wants it
			if err := tc.remove(t.Context(), world.engine, stack.Records); err != nil {
				t.Fatal(err)
			}

			// Then the records do not have it
			stackRecords, _, err = world.engine.GetRecords(t.Context(), stack)
			if err != nil {
				t.Fatal(err)
			}
			if installation := stackRecords.Installations["typo"]; installation != nil {
				t.Errorf("expected typo out of the records, got %+v", installation)
			}
		})
	}
}

// A terraform apply to keeper 2.0.0 was killed once its installer ended, then the
// configuration went back to 1.0.0, which is what the records say. The up must still run:
// the target has 2.0.0.
func TestUpAfterUpgradeThatTheRecordsDoNotHave(t *testing.T) {
	world := newKeeperWorld(t)
	stack := newKeeperStack(t, "1.0.0", memory.New(nil))
	if _, err := world.engine.Up(t.Context(), stack, UpOptions{Policy: plan.PolicyOnChange}); err != nil {
		t.Fatal(err)
	}
	world.addKilledRun("01KILLED", "upgrade")

	result, err := world.engine.Up(t.Context(), stack, UpOptions{Policy: plan.PolicyOnChange, CheckStatuses: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, isPlanned := result.Plan.Node("installation:keeper"); !isPlanned {
		t.Errorf("expected keeper in the plan, got %q with the notes %v", plantest.FormatNodes(result.Plan), result.Plan.Notes)
	}
}

// The records know the stack, and not keeper: only its run object has its state.
func TestUpAfterInstallThatTheRecordsDoNotHave(t *testing.T) {
	t.Run("in the manifest", func(t *testing.T) {
		world := newKeeperWorld(t)
		recordsStore := memory.New(nil)
		shop := Stack{Manifest: decodeManifest(t, shopManifest), Records: recordsStore}
		if _, err := world.engine.Up(t.Context(), shop, UpOptions{Policy: plan.PolicyOnChange}); err != nil {
			t.Fatal(err)
		}
		world.addKilledRun("01KILLED", "install")

		shopWithKeeper := Stack{Manifest: decodeManifest(t, shopManifest), Records: recordsStore}
		shopWithKeeper.Manifest.Installations = append(shopWithKeeper.Manifest.Installations, manifest.Installation{
			Name:   "keeper",
			Bundle: manifest.BundleRef{Version: "1.0.0"},
		})
		result, err := world.engine.Up(t.Context(), shopWithKeeper, UpOptions{Policy: plan.PolicyOnChange})
		if err != nil {
			t.Fatal(err)
		}
		if len(world.staleRuns) > 0 {
			t.Errorf("expected keeper to start from its last state, got %v with the notes %v", world.staleRuns, result.Plan.Notes)
		}
	})

	// keeper is installed, and nothing but its run object says so: it stays, and the up warns.
	t.Run("no longer in the manifest", func(t *testing.T) {
		world := newKeeperWorld(t)
		shop := Stack{Manifest: decodeManifest(t, shopManifest), Records: memory.New(nil)}
		if _, err := world.engine.Up(t.Context(), shop, UpOptions{Policy: plan.PolicyOnChange}); err != nil {
			t.Fatal(err)
		}
		world.addKilledRun("01KILLED", "install")

		result, err := world.engine.Up(t.Context(), shop, UpOptions{Policy: plan.PolicyOnChange})
		if err != nil {
			t.Fatal(err)
		}
		if runObjectActions := world.listRunObjectActions(t); !slices.Contains(runObjectActions, "install keeper") {
			t.Errorf("expected the run object of keeper to be on the target, got %v", runObjectActions)
		}
		hasWarning := slices.ContainsFunc(result.Plan.Warnings, func(warning errdefs.Diagnostic) bool {
			return warning.Subject == "keeper"
		})
		if !hasWarning {
			t.Errorf("expected a warning about keeper, got %v", result.Plan.Warnings)
		}
	})
}

// A command on another Docker does not find the run of the first one. It must not record it
// as lost, nor go on without its outputs.
func TestDownOnAnotherTargetKeepsThePendingRun(t *testing.T) {
	// Given an upgrade on swarm k2x9, whose nemo was killed
	world := newKeeperWorld(t)
	recordsStore := memory.New(nil)
	stack := newKeeperStack(t, "1.0.0", recordsStore)
	if _, err := world.engine.Up(t.Context(), stack, UpOptions{}); err != nil {
		t.Fatal(err)
	}
	recordKilledRun(t, world.fakeWorld, recordsStore, "keeper", "1.0.0", "01KILLED", "upgrade")
	changeStackRecords(t, world.fakeWorld, stack, func(stackRecords *records.StackRecords) {
		stackRecords.Installations["keeper"].PendingRun.LeavesNothingOnTarget = true
	})
	world.addKilledRun("01KILLED", "upgrade")

	// When the stack goes down on docker laptop
	laptop := orchestratortest.NewFakeTarget(records.TargetID{Kind: "docker", ID: "laptop"})
	world.engine.plugins.Orchestrators = orchestrator.Factories{"swarm": laptop.Open}
	_, err := world.engine.Down(t.Context(), stack, DownOptions{})

	// Then the down is refused, and the run is still pending
	if !errors.Is(err, errdefs.ErrPrecondition) {
		t.Fatalf("expected ErrPrecondition, got %v", err)
	}
	expectedError := "keeper: the last upgrade ran on swarm k2x9 and its result was not read yet, but the current target is docker laptop"
	if !strings.Contains(err.Error(), expectedError) {
		t.Fatalf("expected the error %q, got %v", expectedError, err)
	}
	stackRecords, _, err := world.engine.GetRecords(t.Context(), stack)
	if err != nil {
		t.Fatal(err)
	}
	if lastRun := stackRecords.Installations["keeper"].LastRun(); lastRun.Status != records.Running {
		t.Errorf("expected the run recorded running, got %+v", lastRun)
	}

	// When the stack goes up on swarm k2x9 again, then it starts from the last state
	world.engine.plugins.Orchestrators = orchestrator.Factories{"swarm": world.target.Open}
	if _, err := world.engine.Up(t.Context(), stack, UpOptions{}); err != nil {
		t.Fatal(err)
	}
	if len(world.staleRuns) > 0 {
		t.Errorf("expected the up to start from the last state, got %v", world.staleRuns)
	}
}

// Terraform saves the records only if the up returns a result. An up that is refused after it
// has read the end of a run must leave its run object.
func TestUpRefusedKeepsTheRunObjectOfAKilledRun(t *testing.T) {
	// Given records that do not have the last upgrade of keeper
	world := newKeeperWorld(t)
	recordsStore := memory.New(nil)
	if _, err := world.engine.Up(t.Context(), newKeeperStack(t, "1.0.0", recordsStore), UpOptions{}); err != nil {
		t.Fatal(err)
	}
	savedRecords := recordsStore.Document()
	world.addKilledRun("01KILLED", "upgrade")

	// When an up is refused: api requires a database that the manifest does not have
	refusedStack := newKeeperStack(t, "1.0.0", memory.New(savedRecords))
	refusedStack.Manifest.Installations = append(refusedStack.Manifest.Installations, manifest.Installation{
		Name:   "api",
		Bundle: manifest.BundleRef{Version: "1.4.0"},
	})
	result, err := world.engine.Up(t.Context(), refusedStack, UpOptions{Policy: plan.PolicyOnChange})
	if err == nil {
		t.Fatal("expected an error: api requires a database")
	}
	if result != nil {
		t.Fatalf("expected no result, got %+v", result)
	}

	// Then the next up starts from the state of that upgrade
	if _, err := world.engine.Up(t.Context(), newKeeperStack(t, "1.0.0", memory.New(savedRecords)), UpOptions{}); err != nil {
		t.Fatal(err)
	}
	if len(world.staleRuns) > 0 {
		t.Errorf("expected the up to start from the last state, got %v", world.staleRuns)
	}
}

// The up runs what the run that it found makes necessary, and nothing more. The next up has
// nothing to do, and no run object is left.
func TestUpOnChangeAfterRunThatTheRecordsDoNotHave(t *testing.T) {
	const (
		lastRecords   = "last records"
		formerRecords = "records from before the last up"
		noRecords     = "no records"
	)
	tests := []struct {
		name         string
		installation string
		action       string
		exit         driver.Exit
		// records are those that the up is given: lastRecords, formerRecords or noRecords.
		records  string
		manifest string
		// expectedNodes are the beginnings of lines that the plan has.
		expectedNodes []string
	}{
		{
			name:          "upgrade, and the records are rolled back",
			installation:  "database",
			action:        "upgrade",
			records:       formerRecords,
			manifest:      shopManifest,
			expectedNodes: []string{"installation:database upgrade last upgrade failed"},
		},
		{
			name:          "upgrade",
			installation:  "database",
			action:        "upgrade",
			records:       lastRecords,
			manifest:      shopManifest,
			expectedNodes: []string{"installation:database upgrade last upgrade failed"},
		},
		{
			name:          "upgrade whose outputs are lost",
			installation:  "database",
			action:        "upgrade",
			exit:          driver.Exit{LostOutputs: []string{"url"}},
			records:       lastRecords,
			manifest:      shopManifest,
			expectedNodes: []string{"installation:database upgrade last upgrade failed"},
		},
		{
			name:          "uninstall of an installation that others need",
			installation:  "database",
			action:        "uninstall",
			records:       lastRecords,
			manifest:      shopManifest,
			expectedNodes: []string{"installation:database install"},
		},
		{
			name:          "uninstall",
			installation:  "api",
			action:        "uninstall",
			records:       lastRecords,
			manifest:      shopManifest,
			expectedNodes: []string{"installation:api install"},
		},
		{
			name:         "uninstall of an installation that left the manifest",
			installation: "api",
			action:       "uninstall",
			records:      lastRecords,
			manifest:     manifestWithoutAPI,
		},
		{
			name:         "uninstall, and the records were never saved",
			installation: "api",
			action:       "uninstall",
			records:      noRecords,
			manifest:     shopManifest,
			expectedNodes: []string{
				"installation:database upgrade last upgrade failed",
				"installation:api install",
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// Given an installed stack, its records, and a run that they do not have
			world := newFakeWorld(t)
			recordsStore := memory.New(nil)
			shop := Stack{Manifest: decodeManifest(t, shopManifest), Records: recordsStore}
			if _, err := world.engine.Up(t.Context(), shop, UpOptions{Policy: plan.PolicyOnChange}); err != nil {
				t.Fatal(err)
			}
			if tc.records != lastRecords {
				firstRecords := recordsStore.Document()
				if _, err := world.engine.Up(t.Context(), shop, UpOptions{}); err != nil {
					t.Fatal(err)
				}
				if tc.records == formerRecords {
					recordsStore = memory.New(firstRecords)
				} else {
					recordsStore = memory.New(nil)
				}
			}
			addRunObject(world, tc.installation, "01OTHER", tc.action, driver.StateExited, tc.exit)
			runCountBefore := len(world.driver.Operations())

			// When the stack goes up
			stack := Stack{Manifest: decodeManifest(t, tc.manifest), Records: recordsStore}
			result, err := world.engine.Up(t.Context(), stack, UpOptions{Policy: plan.PolicyOnChange})
			if err != nil {
				t.Fatal(err)
			}

			// Then the plan has what that run makes necessary
			nodes := plantest.FormatNodes(result.Plan)
			for _, expectedNode := range tc.expectedNodes {
				hasNode := slices.ContainsFunc(nodes, func(node string) bool {
					return strings.HasPrefix(node, expectedNode)
				})
				if !hasNode {
					t.Errorf("expected %q in the plan, got %q with the notes %v", expectedNode, nodes, result.Plan.Notes)
				}
			}
			for _, action := range world.listActions()[runCountBefore:] {
				if strings.HasPrefix(action, "uninstall") {
					t.Errorf("expected no uninstall, got %q", action)
				}
			}

			// And the next up has nothing to do
			nextResult, err := world.engine.Up(t.Context(), stack, UpOptions{Policy: plan.PolicyOnChange})
			if err != nil {
				t.Fatal(err)
			}
			if nodes := plantest.FormatNodes(nextResult.Plan); len(nodes) != 0 {
				t.Errorf("expected nothing to do for the next up, got %q", nodes)
			}
			if runObjectActions := world.listRunObjectActions(t); len(runObjectActions) != 0 {
				t.Errorf("expected no run object left, got %v", runObjectActions)
			}
		})
	}
}

// The installer of another command still runs, and this one does not wait for it.
func TestUpRefusedWhileAnotherInstallerRuns(t *testing.T) {
	world := newFakeWorld(t)
	shop := Stack{Manifest: decodeManifest(t, shopManifest), Records: memory.New(nil)}
	if _, err := world.engine.Up(t.Context(), shop, UpOptions{Policy: plan.PolicyOnChange}); err != nil {
		t.Fatal(err)
	}
	addRunObject(world, "database", "01OTHER", "upgrade", driver.StateRunning, driver.Exit{})
	world.engine.lockTimeout = 0
	runCountBefore := len(world.driver.Operations())

	_, err := world.engine.Up(t.Context(), shop, UpOptions{Policy: plan.PolicyOnChange})
	if err == nil {
		t.Fatal("expected an error")
	}
	if !strings.Contains(err.Error(), "the installer is still running") {
		t.Errorf("expected the error to name the running installer, got %v", err)
	}
	if actions := world.listActions()[runCountBefore:]; len(actions) != 0 {
		t.Errorf("expected no run, got %v", actions)
	}
}

// A run that ended after its nemo was killed has the dates of the target, not the date at which
// it was read.
func TestRecoveredRunDates(t *testing.T) {
	// Given a killed run that the records have, and one that they do not have
	world := newFakeWorld(t)
	recordsStore := memory.New(nil)
	shop := Stack{Manifest: decodeManifest(t, shopManifest), Records: recordsStore}
	if _, err := world.engine.Up(t.Context(), shop, UpOptions{}); err != nil {
		t.Fatal(err)
	}
	recordKilledRun(t, world, recordsStore, "database", "16.2.0", "01PENDING", "upgrade")
	createdAt := time.Now().Add(-48 * time.Hour).UTC()
	endedAt := time.Now().Add(-47 * time.Hour).UTC()
	world.driver.AddRunObject(driver.RunObject{
		RunReference: driver.RunReference{
			Stack:        "shop",
			Installation: "database",
			RunID:        "01PENDING",
			Target:       testTargetID,
		},
		Action:    "upgrade",
		Modifies:  true,
		State:     driver.StateExited,
		CreatedAt: createdAt,
		EndedAt:   endedAt,
	}, driver.Exit{})
	world.driver.AddRunObject(driver.RunObject{
		RunReference: driver.RunReference{
			Stack:        "shop",
			Installation: "api",
			RunID:        "01UNKNOWN",
			Target:       testTargetID,
		},
		Action:    "upgrade",
		Modifies:  true,
		State:     driver.StateExited,
		CreatedAt: createdAt,
		EndedAt:   endedAt,
	}, driver.Exit{})

	// When the stack goes up
	if _, err := world.engine.Up(t.Context(), shop, UpOptions{}); err != nil {
		t.Fatal(err)
	}

	// Then both have the dates of the target
	pendingRun := findRun(t, world, recordsStore, "database", "01PENDING")
	if !pendingRun.Ended.Equal(endedAt) {
		t.Errorf("run of the records: expected its end at %s, got %s", endedAt, pendingRun.Ended)
	}
	unknownRun := findRun(t, world, recordsStore, "api", "01UNKNOWN")
	if !unknownRun.Created.Equal(createdAt) {
		t.Errorf("run that they do not have: expected its start at %s, got %s", createdAt, unknownRun.Created)
	}
	if !unknownRun.Ended.Equal(endedAt) {
		t.Errorf("run that they do not have: expected its end at %s, got %s", endedAt, unknownRun.Ended)
	}
}
