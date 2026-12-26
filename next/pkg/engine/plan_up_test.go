package engine

import (
	"context"
	"encoding/base64"
	"errors"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/sntns/nemo/next/internal/load"
	"github.com/sntns/nemo/next/pkg/bundle"
	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/driver/drivertest"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/plan"
	"github.com/sntns/nemo/next/pkg/plan/plantest"
	"github.com/sntns/nemo/next/pkg/plugin"
	"github.com/sntns/nemo/next/pkg/records"
	"github.com/sntns/nemo/next/pkg/records/memory"
	"github.com/sntns/nemo/next/pkg/target"
)

func TestPlanUpOnChange(t *testing.T) {
	tests := map[string]struct {
		databaseStatus string
		expectedNodes  []string
	}{
		"database is ready": {
			databaseStatus: "Ready",
		},
		"database failed": {
			databaseStatus: "Failed",
			expectedNodes: []string{
				"installation:database upgrade bundle status: Failed: shop_database 1/1 running",
				"installation:api upgrade parameter db-url known after apply after: installation:database",
			},
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			world := newFakeWorld(t)
			stack := Stack{
				Manifest:       decodeManifest(t, shopManifest),
				RecordsBackend: memory.New(nil),
			}
			options := UpOptions{Policy: plan.PolicyOnChange, CheckStatuses: true}
			if _, err := world.engine.Up(t.Context(), stack, options); err != nil {
				t.Fatal(err)
			}
			world.statuses["database"] = test.databaseStatus

			upPlan, err := world.engine.PlanUp(t.Context(), stack, options)
			if err != nil {
				t.Fatal(err)
			}

			nodes := plantest.FormatNodes(upPlan)
			if !slices.Equal(nodes, test.expectedNodes) {
				t.Errorf("expected plan %q, got %q", test.expectedNodes, nodes)
			}
		})
	}
}

// countingBackend counts the readings of the records.
type countingBackend struct {
	records.Backend
	getCount atomic.Int64
}

func (b *countingBackend) Get(ctx context.Context) ([]byte, error) {
	b.getCount.Add(1)
	return b.Backend.Get(ctx)
}

// Two readings may differ: a plan decides from one.
func TestPlanUpReadsTheRecordsOnce(t *testing.T) {
	world := newFakeWorld(t)
	backend := &countingBackend{Backend: memory.New(nil)}
	stack := Stack{
		Manifest:       decodeManifest(t, shopManifest),
		RecordsBackend: backend,
	}
	if _, err := world.engine.Up(t.Context(), stack, UpOptions{}); err != nil {
		t.Fatal(err)
	}
	backend.getCount.Store(0)

	if _, err := world.engine.PlanUp(t.Context(), stack, UpOptions{Policy: plan.PolicyOnChange}); err != nil {
		t.Fatal(err)
	}

	if getCount := backend.getCount.Load(); getCount != 1 {
		t.Errorf("expected the records read once, got %d times", getCount)
	}
}

// interruptedListDriver is the driver of a plan. During its lists of the run objects,
// another command runs.
type interruptedListDriver struct {
	*drivertest.FakeDriver
	// beforeFirstList and afterSecondList run the other command. One of them is nil.
	beforeFirstList func()
	afterSecondList func()
	listCount       int
}

func (d *interruptedListDriver) Open(plugin.Config) (driver.Driver, error) {
	return d, nil
}

func (d *interruptedListDriver) List(ctx context.Context, stackName string, targetID records.TargetID) ([]driver.RunObject, error) {
	if targetID.IsZero() {
		return d.FakeDriver.List(ctx, stackName, targetID)
	}
	d.listCount++
	if d.listCount == 1 && d.beforeFirstList != nil {
		d.beforeFirstList()
	}
	runObjects, err := d.FakeDriver.List(ctx, stackName, targetID)
	if d.listCount == 2 && d.afterSecondList != nil {
		d.afterSecondList()
	}
	return runObjects, err
}

// A plan takes no lock. After it has read the records, another command may record the end of
// a run, then remove its run object: the result of this run is not lost.
func TestPlanWhileAnotherCommandRecordsARun(t *testing.T) {
	tests := []struct {
		name           string
		isDown         bool
		runsBeforeList bool
		// backend has the records of a caller that saves them itself: the other command
		// leaves its run objects. If it is nil, the records are in the home.
		backend      records.Backend
		expectedNode string
	}{
		{
			name:           "up, run object removed before the list",
			runsBeforeList: true,
			expectedNode:   "installation:keeper upgrade runs at every up",
		},
		{
			name:         "up, run object removed after the list",
			expectedNode: "installation:keeper upgrade runs at every up",
		},
		{
			name:           "up, run object of a run that the other command started and recorded",
			runsBeforeList: true,
			backend:        memory.New(nil),
			expectedNode:   "installation:keeper upgrade runs at every up",
		},
		{
			name:           "down, run object removed before the list",
			isDown:         true,
			runsBeforeList: true,
			expectedNode:   "installation:keeper uninstall requested",
		},
		{
			name:         "down, run object removed after the list",
			isDown:       true,
			expectedNode: "installation:keeper uninstall requested",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// Given an upgrade that ended, and whose end is not recorded yet
			world := newKeeperWorld(t)
			stack := newKeeperStack(t, "1.0.0", tc.backend)
			if _, err := world.engine.Up(t.Context(), stack, UpOptions{}); err != nil {
				t.Fatal(err)
			}
			backend, _, err := world.engine.openRecords(stack)
			if err != nil {
				t.Fatal(err)
			}
			recordKilledRun(t, world.fakeWorld, backend, "keeper", "1.0.0", "01ENDED", "upgrade")
			changeStackRecords(t, world.fakeWorld, stack, func(stackRecords *records.StackRecords) {
				stackRecords.Installations["keeper"].PendingRun.InstallerStarted = true
			})
			world.addKilledRun("01ENDED", "upgrade")

			// When another command records it while a plan is made
			runOtherCommand := func() {
				world.engine.plugins.Drivers = driver.Factories{"docker": world.driver.Open}
				if _, err := world.engine.Up(t.Context(), stack, UpOptions{}); err != nil {
					t.Error(err)
				}
			}
			planDriver := &interruptedListDriver{FakeDriver: world.driver}
			if tc.runsBeforeList {
				planDriver.beforeFirstList = runOtherCommand
			} else {
				planDriver.afterSecondList = runOtherCommand
			}
			world.engine.plugins.Drivers = driver.Factories{"docker": planDriver.Open}
			var stackPlan *plan.Plan
			if tc.isDown {
				stackPlan, err = world.engine.PlanDown(t.Context(), stack, DownOptions{})
			} else {
				stackPlan, err = world.engine.PlanUp(t.Context(), stack, UpOptions{})
			}
			if err != nil {
				t.Fatal(err)
			}

			// Then the plan is made from the records of the other command
			if run := findRun(t, world.fakeWorld, tc.backend, "keeper", "01ENDED"); run.Status != records.Succeeded {
				t.Fatalf("expected the other command to record that 01ENDED succeeded, got %+v", run)
			}
			if nodes := plantest.FormatNodes(stackPlan); !slices.Equal(nodes, []string{tc.expectedNode}) {
				t.Errorf("expected the plan %q, got %q", tc.expectedNode, nodes)
			}
			if texts := listDiagnosticTexts(stackPlan); len(texts) > 0 {
				t.Errorf("expected no warning and no note, got %q", texts)
			}
			stackRecords := loadStackRecords(t, world.fakeWorld, stack)
			if stackPlan.Serial != stackRecords.Serial {
				t.Errorf("expected the serial %d in the plan, got %d", stackRecords.Serial, stackPlan.Serial)
			}
		})
	}
}

const webBundleJSON = `{
  "definitions": {
    "text": {"type": "string"}
  },
  "credentials": {
    "tls-key": {"env": "TLS_KEY", "required": true}
  }
}`

// Nobody has to repair one mistake to see the next.
func TestPlanUpSeveralProblems(t *testing.T) {
	// Given an api without its database, and a web without its credential
	world := newFakeWorld(t)
	world.bundles.pushBundle(t, "web", "1.4.0", decodeBundleDocument(t, webBundleJSON))
	stack := Stack{Manifest: decodeManifest(t, `
schemaVersion: 1
name: shop
target:
  orchestrator: swarm
remote: docker://registry.example.com/shop/{{.Component}}:{{.Version}}
installations:
  - name: api
    bundle: {version: 1.4.0}
  - name: web
    bundle: {version: 1.4.0}
`)}

	_, err := world.engine.PlanUp(t.Context(), stack, UpOptions{})

	if !errors.Is(err, errdefs.ErrInvalid) {
		t.Errorf("expected error %v for api, got %v", errdefs.ErrInvalid, err)
	}
	if !errors.Is(err, errdefs.ErrPrecondition) {
		t.Errorf("expected error %v for web, got %v", errdefs.ErrPrecondition, err)
	}
	var subjects []string
	for _, diagnostic := range errdefs.AsDiagnostics(err) {
		subjects = append(subjects, diagnostic.Subject)
	}
	expectedSubjects := []string{"api", "web"}
	if !slices.Equal(subjects, expectedSubjects) {
		t.Errorf("expected one problem for each of %v, got %v: %v", expectedSubjects, subjects, err)
	}
}

func TestPlanUpConflictingBundles(t *testing.T) {
	tests := map[string]func(installationName string, _ load.Bundle) load.BundleResources{
		"service of the same name": func(string, load.Bundle) load.BundleResources {
			return load.BundleResources{ServiceNames: []string{"api"}}
		},
		"network with other options": func(installationName string, _ load.Bundle) load.BundleResources {
			return load.BundleResources{
				ServiceNames: []string{installationName},
				Networks:     []target.Network{{Name: "shop_shared", Hash: "sha256:" + installationName}},
			}
		},
	}
	for name, renderBundle := range tests {
		t.Run(name, func(t *testing.T) {
			world := newFakeWorld(t)
			world.engine.renderer = resourceRenderer{renderBundle}
			stack := Stack{Manifest: decodeManifest(t, shopManifest)}

			if _, err := world.engine.PlanUp(t.Context(), stack, UpOptions{}); err == nil {
				t.Error("expected the two bundles to be refused, got no error")
			}
		})
	}
}

// The outputs of the killed run are on its run object alone, until a command that writes
// the records reads them. A plan writes nothing, so it must leave the object there.
func TestPlanUpAfterKillWithPorterState(t *testing.T) {
	// Given a bundle of Porter, whose state is in the outputs of its last run, which was
	// killed
	world := newFakeWorld(t)
	address := "docker://registry.example.com/shop/legacy:1.0.0"
	digest := "sha256:" + strings.Repeat("c", 64)
	legacyLoadedBundle, err := load.DecodeBundle(address, "registry.example.com/shop/legacy", digest, []byte(legacyBundle))
	if err != nil {
		t.Fatal(err)
	}
	world.bundles.bundles[address] = legacyLoadedBundle
	world.bundles.digests["registry.example.com/shop/legacy@"+digest] = bundle.PulledBundle{
		Address: address,
		Digest:  digest,
		JSON:    []byte(legacyBundle),
	}
	world.driver.RegisterProgram("registry.example.com/shop/legacy:1.0.0-installer", func(_ context.Context, operation driver.Operation, _ event.Sink) driver.Exit {
		return driver.Exit{
			Outputs: map[string][]byte{
				"porter-state": []byte("state-" + operation.RunID),
				"url":          []byte("https://legacy"),
			},
		}
	})
	stack := Stack{Manifest: decodeManifest(t, `
schemaVersion: 1
name: shop
target: {orchestrator: swarm}
installations:
  - name: legacy
    bundle: {repository: registry.example.com/shop/legacy, version: 1.0.0}
    parameters: {region: gra}
`)}
	if _, err := world.engine.Up(t.Context(), stack, UpOptions{}); err != nil {
		t.Fatal(err)
	}
	killedUpgrade := driver.RunObject{
		RunReference: driver.RunReference{
			Stack:        "shop",
			Installation: "legacy",
			RunID:        "01KILLED",
			Target:       testTargetID,
		},
		Action:   "upgrade",
		Modifies: true,
		State:    driver.StateExited,
	}
	world.driver.AddRunObject(killedUpgrade, driver.Exit{
		Outputs: map[string][]byte{"porter-state": []byte("state-killed")},
	})

	// When a plan is made, then the run object stays
	if _, err := world.engine.PlanUp(t.Context(), stack, UpOptions{}); err != nil {
		t.Errorf("expected a plan, got %v", err)
	}
	runObjects, err := world.driver.List(t.Context(), "shop", testTargetID)
	if err != nil {
		t.Fatal(err)
	}
	if len(runObjects) != 1 {
		t.Errorf("expected the killed run left on the target, got %+v", runObjects)
	}

	// When the stack is upgraded, then Porter gets the state of the killed run
	if _, err := world.engine.Up(t.Context(), stack, UpOptions{}); err != nil {
		t.Fatal(err)
	}
	operations := world.driver.Operations()
	lastOperation := operations[len(operations)-1]
	porterState, err := base64.StdEncoding.DecodeString(string(lastOperation.Files["/porter/state.tgz"]))
	if err != nil {
		t.Fatal(err)
	}
	if string(porterState) != "state-killed" {
		t.Errorf("expected the state of the killed run, got %q", porterState)
	}
}
