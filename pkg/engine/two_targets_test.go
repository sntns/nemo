package engine

// The records of a stack have a part for each target that it is on. A command on one
// target says nothing of the others, as two projects of docker compose.

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/sntns/nemo/pkg/driver"
	"github.com/sntns/nemo/pkg/errdefs"
	"github.com/sntns/nemo/pkg/event"
	"github.com/sntns/nemo/pkg/plan"
	"github.com/sntns/nemo/pkg/records"
	"github.com/sntns/nemo/pkg/records/memory"
	"github.com/sntns/nemo/pkg/target"
)

// The database is on a Docker, the keeper is on none: its state is in its outputs.
const databaseAndKeeperManifest = `
schemaVersion: 1
name: shop
target: {orchestrator: swarm}
remote: docker://registry.example.com/shop/{{.Component}}:{{.Version}}
installations:
  - {name: database, bundle: {version: 16.2.0}}
  - {name: keeper, bundle: {version: 1.0.0}}
`

func TestStackOnTwoTargets(t *testing.T) {
	// Given a stack on the first target
	world := newFakeWorld(t)
	stack := Stack{Manifest: decodeManifest(t, shopManifest)}
	if _, err := world.engine.Up(t.Context(), stack, UpOptions{}); err != nil {
		t.Fatal(err)
	}
	checkActions(t, world.listActionsByTarget(0), "install database on k2x9", "install api on k2x9")

	// When the same manifest reaches another target, then the stack is installed there
	otherTarget := replaceTarget(world, otherTargetID)
	operationCount := len(world.driver.Operations())
	if _, err := world.engine.Up(t.Context(), stack, UpOptions{}); err != nil {
		t.Fatal(err)
	}
	checkActions(t, world.listActionsByTarget(operationCount), "install database on another", "install api on another")

	// And the next up upgrades it there
	operationCount = len(world.driver.Operations())
	if _, err := world.engine.Up(t.Context(), stack, UpOptions{}); err != nil {
		t.Fatal(err)
	}
	checkActions(t, world.listActionsByTarget(operationCount), "upgrade database on another", "upgrade api on another")

	// And the stack is listed once for each target
	checkTwoStacksOfTwoInstallations(t, world)
	stackInfos, err := world.engine.ListStacks(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if stackInfos[0].Target != otherTargetID {
		t.Errorf("expected the first stack on %s, got %s", otherTargetID, stackInfos[0].Target)
	}
	if stackInfos[1].Target != testTargetID {
		t.Errorf("expected the second stack on %s, got %s", testTargetID, stackInfos[1].Target)
	}

	// When it is uninstalled from the other target, then it is on the first one only
	operationCount = len(world.driver.Operations())
	if _, err := world.engine.Down(t.Context(), stack, DownOptions{}); err != nil {
		t.Fatal(err)
	}
	checkActions(t, world.listActionsByTarget(operationCount), "uninstall api on another", "uninstall database on another")
	if otherTarget.HasNetwork("shop_default") {
		t.Error("expected the network removed from the other target")
	}
	if !world.target.HasNetwork("shop_default") {
		t.Error("expected the network to stay on the first target")
	}

	// And the status says where it is
	otherReport, err := world.engine.GetStatus(t.Context(), stack, StatusOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, installation := range otherReport.Installations {
		if installation.Installed {
			t.Errorf("expected %s not installed on the other target", installation.Name)
		}
	}
	expectedNote := "shop is not installed on this target, swarm another, but on swarm k2x9"
	if otherReport.Note != expectedNote {
		t.Errorf("expected note %q, got %q", expectedNote, otherReport.Note)
	}

	// When the manifest reaches the first target again, then the stack is there
	world.setTarget(world.target)
	report, err := world.engine.GetStatus(t.Context(), stack, StatusOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !report.Installations[0].Installed {
		t.Errorf("expected %s installed on the first target", report.Installations[0].Name)
	}
	if report.Note != "" {
		t.Errorf("expected no note, got %q", report.Note)
	}
	operationCount = len(world.driver.Operations())
	if _, err := world.engine.Down(t.Context(), stack, DownOptions{}); err != nil {
		t.Fatal(err)
	}
	checkActions(t, world.listActionsByTarget(operationCount), "uninstall api on k2x9", "uninstall database on k2x9")
}

// checkTwoStacksOfTwoInstallations checks that the home lists two stacks, each with two
// installations.
func checkTwoStacksOfTwoInstallations(t *testing.T, world *fakeWorld) {
	t.Helper()
	stackInfos, err := world.engine.ListStacks(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(stackInfos) != 2 {
		t.Fatalf("expected two stacks, got %+v", stackInfos)
	}
	for _, stackInfo := range stackInfos {
		if stackInfo.Installations != 2 {
			t.Errorf("%s: expected two installations, got %d", stackInfo.Target, stackInfo.Installations)
		}
	}
}

// A caller that reaches no target reads what the last command left, or the part of the
// target that it names.
func TestGetRecordsOfStackOnTwoTargets(t *testing.T) {
	// Given a stack on a first target, then its database alone on another
	world := newFakeWorld(t)
	stack := Stack{Manifest: decodeManifest(t, shopManifest)}
	if _, err := world.engine.Up(t.Context(), stack, UpOptions{}); err != nil {
		t.Fatal(err)
	}
	replaceTarget(world, otherTargetID)
	if _, err := world.engine.Up(t.Context(), stack, UpOptions{Installations: []string{"database"}}); err != nil {
		t.Fatal(err)
	}

	tests := map[string]struct {
		targetID               records.TargetID
		expectedInstalledCount int
	}{
		"no target named": {
			targetID:               records.TargetID{},
			expectedInstalledCount: 1,
		},
		"last target": {
			targetID:               otherTargetID,
			expectedInstalledCount: 1,
		},
		"first target": {
			targetID:               testTargetID,
			expectedInstalledCount: 2,
		},
		"unknown target": {
			targetID:               records.TargetID{Kind: "swarm", ID: "nobody"},
			expectedInstalledCount: 0,
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			stackRecords := loadStackRecords(t, world, Stack{Name: "shop", TargetID: test.targetID})

			installedVersions := stackRecords.ListPresentVersions()
			if len(installedVersions) != test.expectedInstalledCount {
				t.Errorf("expected %d installations, got %v", test.expectedInstalledCount, installedVersions)
			}
			expectedTargets := []records.TargetID{otherTargetID, testTargetID}
			if !slices.Equal(stackRecords.ListTargets(), expectedTargets) {
				t.Errorf("expected targets %v, got %v", expectedTargets, stackRecords.ListTargets())
			}
		})
	}

	t.Run("runs of every target", func(t *testing.T) {
		runs, isRecorded := loadStackRecords(t, world, Stack{Name: "shop"}).ListRuns("database")
		if !isRecorded {
			t.Fatal("expected database recorded")
		}
		var runTargets []records.TargetID
		for _, run := range runs {
			runTargets = append(runTargets, run.Target)
		}
		expectedTargets := []records.TargetID{testTargetID, otherTargetID}
		if !slices.Equal(runTargets, expectedTargets) {
			t.Errorf("expected one run on each of %v, got %+v", expectedTargets, runs)
		}
	})
}

func TestRemoveRecordsOfStackOnTwoTargets(t *testing.T) {
	// Given a stack on two targets
	world := newFakeWorld(t)
	stack := Stack{Manifest: decodeManifest(t, shopManifest)}
	if _, err := world.engine.Up(t.Context(), stack, UpOptions{}); err != nil {
		t.Fatal(err)
	}
	replaceTarget(world, otherTargetID)
	if _, err := world.engine.Up(t.Context(), stack, UpOptions{}); err != nil {
		t.Fatal(err)
	}

	// When its records are removed without force, then what is installed is said
	err := world.engine.RemoveRecords(t.Context(), Stack{Name: "shop"}, RemoveRecordsOptions{})
	if !errors.Is(err, errdefs.ErrPrecondition) {
		t.Errorf("expected error %v, got %v", errdefs.ErrPrecondition, err)
	}
	checkErrorContains(t, err, "api, database on swarm another; api, database on swarm k2x9")

	// When those of one target are removed, then the others stay
	firstTarget := Stack{Name: "shop", TargetID: testTargetID}
	if err := world.engine.RemoveRecords(t.Context(), firstTarget, RemoveRecordsOptions{Force: true}); err != nil {
		t.Fatal(err)
	}
	remainingTargets := loadStackRecords(t, world, Stack{Name: "shop"}).ListTargets()
	expectedTargets := []records.TargetID{otherTargetID}
	if !slices.Equal(remainingTargets, expectedTargets) {
		t.Errorf("expected targets %v, got %v", expectedTargets, remainingTargets)
	}

	// When no target is named, then all are removed
	if err := world.engine.RemoveRecords(t.Context(), Stack{Name: "shop"}, RemoveRecordsOptions{Force: true}); err != nil {
		t.Fatal(err)
	}
	stackInfos, err := world.engine.ListStacks(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(stackInfos) != 0 {
		t.Errorf("expected no stack left, got %+v", stackInfos)
	}
}

// The stack moves to another target. nemo leaves it on the first, and still knows what is
// there: it is not installed over it if the stack comes back.
func TestUpStackThatMovesToAnotherTarget(t *testing.T) {
	// Given a stack on a first target
	world := newFakeWorld(t)
	stack := Stack{
		Manifest: decodeManifest(t, strings.Replace(shopManifest, "  orchestrator: swarm\n", "  orchestrator: swarm\n  host: ssh://vm1\n", 1)),
		Records:  memory.New(nil),
	}
	options := UpOptions{Policy: plan.PolicyOnChange, PreviousTargetIDs: []records.TargetID{testTargetID}}
	if _, err := world.engine.Up(t.Context(), stack, options); err != nil {
		t.Fatal(err)
	}

	if _, hasAddress := loadStackRecords(t, world, stack).Addresses["swarm k2x9"]; !hasAddress {
		t.Error("expected the address of the first target")
	}

	// When its install on another target fails, then the records have both targets
	replaceTarget(world, otherTargetID)
	world.failInstallers("no space left on device")
	if _, err := world.engine.Up(t.Context(), stack, options); err == nil {
		t.Fatal("expected the install to fail, got no error")
	}
	formerInstallations := loadStackRecords(t, world, stack).ListInstallationsByOtherTarget()
	if len(formerInstallations["swarm k2x9"]) != 2 {
		t.Errorf("expected two installations on the first target, got %v", formerInstallations)
	}

	// And the next plan warns of the first
	world.setDatabaseURL("postgres://shop_database:5432")
	reviewedPlan, err := world.engine.PlanUp(t.Context(), stack, options)
	if err != nil {
		t.Fatal(err)
	}
	if len(reviewedPlan.Warnings) != 1 {
		t.Fatalf("expected one warning, got %v", reviewedPlan.Warnings)
	}
	checkErrorContains(t, reviewedPlan.Warnings, "the stack is also installed on swarm k2x9 at ssh://vm1 (api, database)")

	// When its install succeeds, then the records still have the first
	if _, err := world.engine.Apply(t.Context(), stack, reviewedPlan, ApplyOptions{}); err != nil {
		t.Fatal(err)
	}
	stackRecords := loadStackRecords(t, world, stack)
	if len(stackRecords.ListInstallationsByOtherTarget()["swarm k2x9"]) != 2 {
		t.Errorf("expected two installations on the first target, got %v", stackRecords.ListInstallationsByOtherTarget())
	}
	if len(stackRecords.ListPresentVersions()) != 2 {
		t.Errorf("expected two installations, got %v", stackRecords.ListPresentVersions())
	}

	// And nothing is installed again on the first, if the stack comes back
	world.setTarget(world.target)
	returnPlan, err := world.engine.PlanUp(t.Context(), stack, UpOptions{
		Policy:            plan.PolicyOnChange,
		PreviousTargetIDs: []records.TargetID{otherTargetID},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, node := range returnPlan.Nodes {
		if node.Action == plan.ActionInstall {
			t.Errorf("expected no install on the first target, got %s", node.ID)
		}
	}
}

// What is on no Docker belongs to the stack, whichever Docker runs its installer: with
// a Docker that was created again, it must not be installed twice.
func TestInstallationOnNoTargetWhenTheTargetChanges(t *testing.T) {
	const keeperOnSwarm = `
schemaVersion: 1
name: shop
target: {orchestrator: swarm}
remote: docker://registry.example.com/shop/{{.Component}}:{{.Version}}
installations:
  - {name: keeper, bundle: {version: 1.0.0}}
`
	const keeperWithoutOrchestrator = `
schemaVersion: 1
name: shop
remote: docker://registry.example.com/shop/{{.Component}}:{{.Version}}
installations:
  - {name: keeper, bundle: {version: 1.0.0}}
`
	for name, firstManifest := range map[string]string{
		"target created again": keeperOnSwarm,
		"target named later":   keeperWithoutOrchestrator,
	} {
		t.Run(name, func(t *testing.T) {
			// Given a keeper installed alone
			world := newKeeperWorld(t)
			firstStack := Stack{Manifest: decodeManifest(t, firstManifest)}
			if _, err := world.engine.Up(t.Context(), firstStack, UpOptions{}); err != nil {
				t.Fatal(err)
			}

			// When the stack goes on another target with a database, twice, then back
			stack := Stack{Manifest: decodeManifest(t, databaseAndKeeperManifest)}
			actionCount := len(world.listActions())
			replaceTarget(world.fakeWorld, otherTargetID)
			for range 2 {
				if _, err := world.engine.Up(t.Context(), stack, UpOptions{}); err != nil {
					t.Fatal(err)
				}
			}
			world.setTarget(world.target)
			if _, err := world.engine.Up(t.Context(), stack, UpOptions{}); err != nil {
				t.Fatal(err)
			}

			// Then the database is installed on each target, and the keeper only upgraded,
			// from its last state
			actions := world.listActions()[actionCount:]
			slices.Sort(actions)
			checkActions(t, actions,
				"install database", "install database",
				"upgrade database",
				"upgrade keeper", "upgrade keeper", "upgrade keeper",
			)
			if len(world.staleRuns) > 0 {
				t.Errorf("expected the keeper to get its last state, got %v", world.staleRuns)
			}
			checkTwoStacksOfTwoInstallations(t, world.fakeWorld)

			// When the stack leaves one target, then the keeper stays
			actionCount = len(world.listActions())
			result, err := world.engine.Down(t.Context(), stack, DownOptions{})
			if err != nil {
				t.Fatal(err)
			}
			checkActions(t, world.listActions()[actionCount:], "uninstall database")
			checkErrorContains(t, result.Plan.Warnings, "keeper: not uninstalled: the bundle creates nothing on the target, and swarm another still has a part of the stack")

			// When it leaves the last one, then the keeper goes too. Neither installation
			// depends on the other: they are uninstalled at once.
			replaceTarget(world.fakeWorld, otherTargetID)
			actionCount = len(world.listActions())
			if _, err := world.engine.Down(t.Context(), stack, DownOptions{}); err != nil {
				t.Fatal(err)
			}
			actions = world.listActions()[actionCount:]
			slices.Sort(actions)
			checkActions(t, actions, "uninstall database", "uninstall keeper")
		})
	}
}

// A manifest of the same name on another Docker, for development, takes nothing from
// production, unless the command names it.
func TestInstallationOnNoTargetSharedByTwoTargets(t *testing.T) {
	tests := map[string]struct {
		runCommand      func(engine *Engine, developmentStack Stack) (*Result, error)
		expectedActions []string
		isKeeperKept    bool
	}{
		"up that does not list it": {
			runCommand: func(engine *Engine, developmentStack Stack) (*Result, error) {
				return engine.Up(t.Context(), developmentStack, UpOptions{})
			},
			expectedActions: []string{"install database"},
			isKeeperKept:    true,
		},
		"down": {
			runCommand: func(engine *Engine, developmentStack Stack) (*Result, error) {
				return engine.Down(t.Context(), developmentStack, DownOptions{})
			},
			isKeeperKept: true,
		},
		"down that names it": {
			runCommand: func(engine *Engine, developmentStack Stack) (*Result, error) {
				return engine.Down(t.Context(), developmentStack, DownOptions{Installations: []string{"keeper"}})
			},
			expectedActions: []string{"uninstall keeper"},
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			// Given a keeper in production
			world := newKeeperWorld(t)
			productionStack := Stack{Manifest: decodeManifest(t, databaseAndKeeperManifest)}
			if _, err := world.engine.Up(t.Context(), productionStack, UpOptions{}); err != nil {
				t.Fatal(err)
			}
			actionCount := len(world.listActions())

			// When a command runs on another Docker, with a manifest that has no keeper
			replaceTarget(world.fakeWorld, otherTargetID)
			developmentStack := Stack{Manifest: decodeManifest(t, manifestWithoutAPI)}
			result, err := test.runCommand(world.engine, developmentStack)
			if err != nil {
				t.Fatal(err)
			}

			// Then the keeper stays, with a warning, unless it was named
			checkActions(t, world.listActions()[actionCount:], test.expectedActions...)
			hasWarning := strings.Contains(result.Plan.Warnings.Error(), "keeper: not uninstalled: the bundle creates nothing on the target")
			if hasWarning != test.isKeeperKept {
				t.Errorf("expected a warning that the keeper stays: %t, got %v", test.isKeeperKept, result.Plan.Warnings)
			}
		})
	}
}

// The stack left a Docker. What stays there does not keep the keeper, which nobody else
// uses: it would be lost with the state of Terraform.
func TestInstallationOnNoTargetAfterMove(t *testing.T) {
	tests := map[string]struct {
		runCommand      func(engine *Engine, stack Stack) error
		expectedActions []string
	}{
		"down": {
			runCommand: func(engine *Engine, stack Stack) error {
				_, err := engine.Down(t.Context(), stack, DownOptions{PreviousTargetIDs: []records.TargetID{testTargetID}})
				return err
			},
			expectedActions: []string{"uninstall database", "uninstall keeper"},
		},
		"up of a manifest without it": {
			runCommand: func(engine *Engine, stack Stack) error {
				stack.Manifest = decodeManifest(t, manifestWithoutAPI)
				_, err := engine.Up(t.Context(), stack, UpOptions{
					Policy:            plan.PolicyOnChange,
					PreviousTargetIDs: []records.TargetID{testTargetID},
				})
				return err
			},
			expectedActions: []string{"uninstall keeper"},
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			world := newKeeperWorld(t)
			stack := Stack{
				Manifest: decodeManifest(t, databaseAndKeeperManifest),
				Records:  memory.New(nil),
			}
			if _, err := world.engine.Up(t.Context(), stack, UpOptions{}); err != nil {
				t.Fatal(err)
			}
			replaceTarget(world.fakeWorld, otherTargetID)
			if _, err := world.engine.Up(t.Context(), stack, UpOptions{PreviousTargetIDs: []records.TargetID{testTargetID}}); err != nil {
				t.Fatal(err)
			}
			actionCount := len(world.listActions())

			if err := test.runCommand(world.engine, stack); err != nil {
				t.Fatal(err)
			}

			actions := world.listActions()[actionCount:]
			slices.Sort(actions)
			checkActions(t, actions, test.expectedActions...)
			remainingInstallations := loadStackRecords(t, world.fakeWorld, stack).ListInstallationsByOtherTarget()["swarm k2x9"]
			if !slices.Equal(remainingInstallations, []string{"database"}) {
				t.Errorf("expected the database still recorded on the first target, got %v", remainingInstallations)
			}
		})
	}
}

// A run that was killed, or an action that was invoked, on one Docker does not tie the
// keeper to that Docker.
func TestUpInstallationOnNoTargetAfterKillOnAnotherTarget(t *testing.T) {
	// Given a keeper whose last runs on the first target are an action and a killed upgrade
	world := newKeeperWorld(t)
	stack := Stack{
		Manifest: decodeManifest(t, databaseAndKeeperManifest),
		Records:  memory.New(nil),
	}
	if _, err := world.engine.Up(t.Context(), stack, UpOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := world.engine.Invoke(t.Context(), stack, "keeper", "compact", InvokeOptions{}); err != nil {
		t.Fatal(err)
	}
	world.addKilledRun("01ZKILLED", "upgrade")
	if _, err := world.engine.Up(t.Context(), stack, UpOptions{Installations: []string{"database"}}); err != nil {
		t.Fatal(err)
	}

	// When the stack goes on another target
	replaceTarget(world.fakeWorld, otherTargetID)
	if _, err := world.engine.Up(t.Context(), stack, UpOptions{}); err != nil {
		t.Fatal(err)
	}

	// Then the keeper is upgraded from its last state. It runs beside the database: either
	// may be the last.
	actions := world.listActions()
	if !slices.Contains(actions[len(actions)-2:], "upgrade keeper") {
		t.Errorf("expected the keeper upgraded, got %v", actions)
	}
	if len(world.staleRuns) > 0 {
		t.Errorf("expected the keeper to get its last state, got %v", world.staleRuns)
	}
}

// The end of a run is on the Docker that ran it, which may be gone.
func TestUpInstallationOnNoTargetWithRunOnLostTarget(t *testing.T) {
	// Given a keeper whose upgrade was killed on a second target, and a third target
	world := newKeeperWorld(t)
	stack := Stack{
		Manifest: decodeManifest(t, databaseAndKeeperManifest),
		Records:  memory.New(nil),
	}
	if _, err := world.engine.Up(t.Context(), stack, UpOptions{}); err != nil {
		t.Fatal(err)
	}
	replaceTarget(world.fakeWorld, otherTargetID)
	if _, err := world.engine.Up(t.Context(), stack, UpOptions{}); err != nil {
		t.Fatal(err)
	}
	changeStackRecords(t, world.fakeWorld, stack, func(stackRecords *records.StackRecords) {
		keeper := stackRecords.Installations["keeper"]
		keeper.PendingRun = &records.PendingRun{
			ID:                    "01KILLED",
			Action:                "upgrade",
			Target:                otherTargetID,
			LeavesNothingOnTarget: true,
			InstallerStarted:      true,
			Bundle:                keeper.Bundle,
		}
	})
	replaceTarget(world.fakeWorld, records.TargetID{Kind: "swarm", ID: "third"})

	// Then an up says where the run is
	_, err := world.engine.PlanUp(t.Context(), stack, UpOptions{})
	checkErrorContains(t, err, "keeper: the last upgrade ran on swarm another and its result was not read yet")

	// Unless the stack leaves that target
	if _, err := world.engine.PlanUp(t.Context(), stack, UpOptions{PreviousTargetIDs: []records.TargetID{otherTargetID}}); err != nil {
		t.Errorf("expected a plan for a stack that leaves the second target, got %v", err)
	}

	// When the records of that target are removed, then an up goes on
	stackOnLostTarget := stack
	stackOnLostTarget.TargetID = otherTargetID
	if err := world.engine.RemoveRecords(t.Context(), stackOnLostTarget, RemoveRecordsOptions{Force: true}); err != nil {
		t.Fatal(err)
	}
	remainingTargets := loadStackRecords(t, world.fakeWorld, stack).ListTargets()
	if slices.Contains(remainingTargets, otherTargetID) {
		t.Errorf("expected the second target forgotten, got %v", remainingTargets)
	}
	if _, err := world.engine.Up(t.Context(), stack, UpOptions{}); err != nil {
		t.Errorf("expected the stack installed, got %v", err)
	}
}

// An installation is on a Docker or on none. Here version 1.0.0 drives no Docker any
// more.
func TestUpInstallationThatLeavesItsDocker(t *testing.T) {
	const manifestHead = `
schemaVersion: 1
name: shop
target: {orchestrator: swarm}
remote: docker://registry.example.com/shop/{{.Component}}:{{.Version}}
installations:
`
	// Given a keeper that is on the first target
	world := newKeeperWorld(t)
	world.bundles.pushBundle(t, "keeper", "0.9.0", decodeBundleDocument(t, bundleWithoutDependencyJSON))
	world.driver.RegisterProgram("registry.example.com/shop/keeper:0.9.0-installer", succeedInstaller)
	formerStack := Stack{Manifest: decodeManifest(t, manifestHead+"  - {name: keeper, bundle: {version: 0.9.0}}\n")}
	if _, err := world.engine.Up(t.Context(), formerStack, UpOptions{}); err != nil {
		t.Fatal(err)
	}
	newStack := Stack{Manifest: decodeManifest(t, manifestHead+"  - {name: keeper, bundle: {version: 1.0.0}}\n")}

	// When its new version is installed from another target, then it is refused
	replaceTarget(world.fakeWorld, otherTargetID)
	_, err := world.engine.Up(t.Context(), newStack, UpOptions{})
	checkErrorContains(t, err, "keeper: already installed on swarm k2x9 from another bundle. This bundle creates nothing on the target, so it can be installed only once for the whole stack")

	// When it is installed from the target that has it, then it is upgraded
	world.setTarget(world.target)
	if _, err := world.engine.Up(t.Context(), newStack, UpOptions{}); err != nil {
		t.Errorf("expected the keeper upgraded, got %v", err)
	}
}

// Another Docker may run the installer of a bundle that drives none.
func TestInstallationOnNoTargetFromAnotherDocker(t *testing.T) {
	world := newKeeperWorld(t)
	stack := newKeeperStack(t, "1.0.0", memory.New(nil))
	if _, err := world.engine.Up(t.Context(), stack, UpOptions{}); err != nil {
		t.Fatal(err)
	}
	replaceTarget(world.fakeWorld, otherTargetID)

	upPlan, err := world.engine.PlanUp(t.Context(), stack, UpOptions{Policy: plan.PolicyOnChange})
	if err != nil {
		t.Fatal(err)
	}
	if len(upPlan.Nodes) != 0 {
		t.Errorf("expected nothing to do, got %v", upPlan)
	}
	if len(upPlan.Warnings) != 0 {
		t.Errorf("expected no warning, got %v", upPlan.Warnings)
	}

	if _, err := world.engine.Up(t.Context(), stack, UpOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := world.engine.Down(t.Context(), stack, DownOptions{}); err != nil {
		t.Fatal(err)
	}
	checkActions(t, world.listActionsByTarget(0),
		"install keeper on k2x9",
		"upgrade keeper on another",
		"uninstall keeper on another",
	)
	if len(world.staleRuns) > 0 {
		t.Errorf("expected the keeper to get its last state, got %v", world.staleRuns)
	}
}

// A cluster that was created again has nothing of the stack. Until the install on it
// succeeds, the records say where the stack was.
func TestUpClusterCreatedAgain(t *testing.T) {
	// Given a keeper on a cluster, that installs only what is not there, as Helm
	world := newKeeperWorld(t)
	world.target.SetCapabilities(target.Capabilities{})
	releases := map[string]bool{}
	unreachableTarget := ""
	var actions []string
	world.driver.RegisterProgram("registry.example.com/shop/keeper:1.0.0-installer", func(_ context.Context, operation driver.Operation, _ event.Sink) driver.Exit {
		targetName := operation.Target.ID
		actions = append(actions, operation.Action+" on "+targetName+" from "+operation.Environment["TFSTATE"])
		if targetName == unreachableTarget {
			return driver.Exit{Code: 1, Message: "connection refused"}
		}
		if operation.Action == "install" && releases[targetName] {
			return driver.Exit{Code: 1, Message: "install of what is installed"}
		}
		if operation.Action != "install" && !releases[targetName] {
			return driver.Exit{Code: 1, Message: operation.Action + " of what is not installed"}
		}
		releases[targetName] = operation.Action != "uninstall"
		return driver.Exit{
			Outputs: map[string][]byte{"tfstate": []byte("the state on " + targetName)},
		}
	})
	stack := newKeeperStack(t, "1.0.0", memory.New(nil))
	options := UpOptions{Policy: plan.PolicyOnChange, PreviousTargetIDs: []records.TargetID{testTargetID}}
	if _, err := world.engine.Up(t.Context(), stack, options); err != nil {
		t.Fatal(err)
	}

	// When the install on a new cluster fails
	newCluster := replaceTarget(world.fakeWorld, otherTargetID)
	newCluster.SetCapabilities(target.Capabilities{})
	unreachableTarget = otherTargetID.ID
	if _, err := world.engine.Up(t.Context(), stack, options); err == nil {
		t.Fatal("expected the install to fail, got no error")
	}

	// Then the records have it on the first cluster, and a failed run on the new one
	failedKeeper := loadStackRecords(t, world.fakeWorld, stack).Installations["keeper"]
	if failedKeeper.Installed {
		t.Errorf("expected the keeper not installed on the new cluster, got %+v", failedKeeper)
	}
	if failedKeeper.LastRun().Target != otherTargetID {
		t.Errorf("expected the last run on the new cluster, got %+v", failedKeeper.LastRun())
	}
	if failedKeeper.LastRun().Status != records.Failed {
		t.Errorf("expected the last run failed, got %+v", failedKeeper.LastRun())
	}
	stackOnFirstCluster := stack
	stackOnFirstCluster.TargetID = testTargetID
	installedKeeper := loadStackRecords(t, world.fakeWorld, stackOnFirstCluster).Installations["keeper"]
	if !installedKeeper.Installed {
		t.Errorf("expected the keeper installed on the first cluster, got %+v", installedKeeper)
	}
	world.setTarget(world.target)
	firstClusterPlan, err := world.engine.PlanUp(t.Context(), stack, UpOptions{Policy: plan.PolicyOnChange})
	if err != nil {
		t.Fatal(err)
	}
	if len(firstClusterPlan.Nodes) != 0 {
		t.Errorf("expected nothing to do on the first cluster, got %v", firstClusterPlan)
	}

	// When the new cluster answers, then the keeper is installed there once, from no state
	world.setTarget(newCluster)
	unreachableTarget = ""
	for range 2 {
		if _, err := world.engine.Up(t.Context(), stack, options); err != nil {
			t.Error(err)
		}
	}
	if _, err := world.engine.Down(t.Context(), stack, DownOptions{}); err != nil {
		t.Error(err)
	}
	checkActions(t, actions,
		"install on k2x9 from ",
		"install on another from ",
		"install on another from ",
		"uninstall on another from the state on another",
	)
}
