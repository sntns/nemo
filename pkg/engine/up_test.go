package engine

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sntns/nemo/internal/load"
	"github.com/sntns/nemo/pkg/driver"
	"github.com/sntns/nemo/pkg/errdefs"
	"github.com/sntns/nemo/pkg/event"
	"github.com/sntns/nemo/pkg/manifest"
	"github.com/sntns/nemo/pkg/plan/plantest"
	"github.com/sntns/nemo/pkg/records"
	"github.com/sntns/nemo/pkg/records/memory"
	"github.com/sntns/nemo/pkg/target"
)

func TestUpNewStack(t *testing.T) {
	world := newFakeWorld(t)
	stack := Stack{Manifest: decodeManifest(t, shopManifest)}

	result, err := world.engine.Up(t.Context(), stack, UpOptions{})
	if err != nil {
		t.Fatal(err)
	}

	checkActions(t, world.listActions(), "install database", "install api")
	if !world.target.HasNetwork("shop_default") {
		t.Error("expected the network of the stack created")
	}
	apiEnvironment := world.getLastEnvironment(t, "install api")
	if apiEnvironment["DB_URL"] != "postgres://shop_database:5432" {
		t.Errorf("expected api to get the output of database, got %v", apiEnvironment)
	}
	if apiEnvironment["LOG_LEVEL"] != "info" {
		t.Errorf("expected api to get the log level of the manifest, got %v", apiEnvironment)
	}
	if result.Records.Origin != "NEMO_HOME" {
		t.Errorf("expected the records in NEMO_HOME, got %+v", result.Records)
	}
	if result.Serial == 0 {
		t.Error("expected the serial of the records, got 0")
	}
	for _, emittedEvent := range world.events.Events() {
		if strings.Contains(emittedEvent.Text, "\x1b") {
			t.Errorf("expected no escape sequence in the events, got %q", emittedEvent.Text)
		}
	}
}

func TestUpInstalledStack(t *testing.T) {
	world := newFakeWorld(t)
	stack := Stack{Manifest: decodeManifest(t, shopManifest)}
	if _, err := world.engine.Up(t.Context(), stack, UpOptions{}); err != nil {
		t.Fatal(err)
	}
	actionCount := len(world.listActions())

	result, err := world.engine.Up(t.Context(), stack, UpOptions{})
	if err != nil {
		t.Fatal(err)
	}

	expectedNodes := []string{
		"installation:database upgrade runs at every up",
		"installation:api upgrade runs at every up; parameter db-url known after apply after: installation:database",
	}
	if nodes := plantest.FormatNodes(result.Plan); !slices.Equal(nodes, expectedNodes) {
		t.Errorf("expected plan %q, got %q", expectedNodes, nodes)
	}
	checkActions(t, world.listActions()[actionCount:], "upgrade database", "upgrade api")
}

// The bundle of a dropped installation comes from the records: its tag may be gone.
func TestUpDroppedInstallation(t *testing.T) {
	// Given a stack that was upgraded, and whose api has no tag any more
	world := newFakeWorld(t)
	stack := Stack{Manifest: decodeManifest(t, shopManifest)}
	for range 2 {
		if _, err := world.engine.Up(t.Context(), stack, UpOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	world.bundles.removeBundle("docker://registry.example.com/shop/api:1.4.0")
	actionCount := len(world.listActions())

	// When api is dropped from the manifest
	stackWithoutAPI := Stack{Manifest: decodeManifest(t, manifestWithoutAPI)}
	if _, err := world.engine.Up(t.Context(), stackWithoutAPI, UpOptions{}); err != nil {
		t.Fatal(err)
	}

	// Then its recorded bundle uninstalls it, with its recorded parameters
	checkActions(t, world.listActions()[actionCount:], "upgrade database", "uninstall api")
	operations := world.driver.Operations()
	uninstall := operations[len(operations)-1]
	if uninstall.Image != "registry.example.com/shop/api:1.4.0-installer" {
		t.Errorf("expected the installer of api, got %s", uninstall.Image)
	}
	if !strings.Contains(string(uninstall.Bundle), `"name": "api"`) {
		t.Errorf("expected the bundle of api, got %s", uninstall.Bundle)
	}
	if uninstall.Environment["LOG_LEVEL"] != "info" {
		t.Errorf("expected the recorded log level, got %v", uninstall.Environment)
	}

	// And the network, which database uses, stays
	if !world.target.HasNetwork("shop_default") {
		t.Error("expected the network to stay")
	}
}

func TestUpInstallerFailure(t *testing.T) {
	// Given a database whose installer fails
	world := newFakeWorld(t)
	world.driver.RegisterProgram("registry.example.com/shop/database:16.2.0-installer", func(context.Context, driver.Operation, event.Sink) driver.Exit {
		return driver.Exit{Code: 2, Message: "disk full"}
	})
	stack := Stack{Manifest: decodeManifest(t, shopManifest)}

	// When the stack is installed
	result, err := world.engine.Up(t.Context(), stack, UpOptions{})
	var applyError *ApplyError
	if !errors.As(err, &applyError) {
		t.Fatalf("expected an ApplyError, got %v", err)
	}
	if result == nil {
		t.Fatal("expected the result of what ran, got none")
	}

	// Then only what depends on database does not run
	nodeStatuses := map[string]string{}
	for _, node := range result.Nodes {
		nodeStatuses[node.ID] = string(node.Status)
	}
	for nodeID, expectedStatus := range map[string]string{
		"network:shop_default":  "done",
		"installation:database": "failed",
		"installation:api":      "not run",
	} {
		if nodeStatuses[nodeID] != expectedStatus {
			t.Errorf("%s: expected status %q, got %q", nodeID, expectedStatus, nodeStatuses[nodeID])
		}
	}

	// And the next up installs database again
	nextPlan, err := world.engine.PlanUp(t.Context(), stack, UpOptions{})
	if err != nil {
		t.Fatal(err)
	}
	nodes := plantest.FormatNodes(nextPlan)
	if !slices.Contains(nodes, "installation:database install last install failed") {
		t.Errorf("expected database to be installed again, got %q", nodes)
	}
}

func TestUpAfterKill(t *testing.T) {
	// Given a stack whose last upgrade was killed: its installer ended with no nemo to
	// record it. A status that was killed too left its run object.
	world := newFakeWorld(t)
	stack := Stack{Manifest: decodeManifest(t, shopManifest)}
	if _, err := world.engine.Up(t.Context(), stack, UpOptions{}); err != nil {
		t.Fatal(err)
	}
	recordsStore, _, err := world.engine.openRecords(stack)
	if err != nil {
		t.Fatal(err)
	}
	recordKilledRun(t, world, recordsStore, "database", "16.2.0", "01KILLED", "upgrade")
	killedUpgrade := driver.RunObject{
		RunReference: driver.RunReference{
			Stack:        "shop",
			Installation: "database",
			RunID:        "01KILLED",
			Target:       testTargetID,
		},
		Action:   "upgrade",
		Modifies: true,
		State:    driver.StateExited,
	}
	world.driver.AddRunObject(killedUpgrade, driver.Exit{
		Outputs: map[string][]byte{"url": []byte("postgres://moved:5432")},
	})
	killedStatus := driver.RunObject{
		RunReference: driver.RunReference{
			Stack:        "shop",
			Installation: "database",
			RunID:        "01STATUS",
			Target:       testTargetID,
		},
		Action:    "io.cnab.status",
		State:     driver.StateExited,
		CreatedAt: time.Now().Add(-2 * time.Hour),
	}
	world.driver.AddRunObject(killedStatus, driver.Exit{})
	actionCount := len(world.listActions())

	// When the stack is upgraded
	result, err := world.engine.Up(t.Context(), stack, UpOptions{})
	if err != nil {
		t.Fatal(err)
	}

	// Then the end of the killed upgrade is recorded, and said
	killedRun := findRun(t, world, recordsStore, "database", "01KILLED")
	if killedRun.Status != records.Succeeded {
		t.Errorf("expected the killed upgrade recorded as succeeded, got %+v", killedRun)
	}
	if len(result.Plan.Notes) != 1 {
		t.Fatalf("expected one note, got %v", result.Plan.Notes)
	}
	expectedNote := "the last upgrade ended while nemo was not running, with status succeeded, which is now recorded (run 01KILLED)"
	if !strings.Contains(result.Plan.Notes[0].Summary, expectedNote) {
		t.Errorf("expected note %q, got %q", expectedNote, result.Plan.Notes[0].Summary)
	}

	// And the stack is upgraded as usual
	nodes := plantest.FormatNodes(result.Plan)
	if nodes[0] != "installation:database upgrade runs at every up" {
		t.Errorf("expected database to be upgraded as usual, got %q", nodes)
	}
	checkActions(t, world.listActions()[actionCount:], "upgrade database", "upgrade api")

	// And no run object stays on the target
	runObjects, err := world.driver.List(t.Context(), "shop", testTargetID)
	if err != nil {
		t.Fatal(err)
	}
	if len(runObjects) != 0 {
		t.Errorf("expected no run object left, got %+v", runObjects)
	}
}

func TestUpCreateOnly(t *testing.T) {
	// Given a stack that was created
	world := newFakeWorld(t)
	stack := Stack{
		Manifest: decodeManifest(t, manifestWithoutAPI),
		Records:  memory.New(nil),
	}
	createOptions := UpOptions{CreateOnly: true}
	if _, err := world.engine.Up(t.Context(), stack, createOptions); err != nil {
		t.Fatal(err)
	}
	actionCount := len(world.listActions())

	// When it is created again, then it is refused
	_, err := world.engine.Up(t.Context(), stack, createOptions)
	if !errors.Is(err, errdefs.ErrAlreadyExists) {
		t.Errorf("expected error %v, got %v", errdefs.ErrAlreadyExists, err)
	}
	checkErrorContains(t, err, "shop: the stack already exists, with database")
	checkActions(t, world.listActions()[actionCount:])

	// When it is uninstalled, then it can be created again
	if _, err := world.engine.Down(t.Context(), stack, DownOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := world.engine.Up(t.Context(), stack, createOptions); err != nil {
		t.Errorf("expected a stack created again, got %v", err)
	}
}

// A stack that exists is another one's, such as that of another Terraform configuration: to
// record how its runs ended is not for the command that is refused.
func TestCreateOnlyWritesNothingOnStackThatExists(t *testing.T) {
	createOptions := UpOptions{CreateOnly: true}
	tests := []struct {
		name   string
		create func(t *testing.T, engine *Engine, stack Stack) error
	}{
		{
			name: "up",
			create: func(t *testing.T, engine *Engine, stack Stack) error {
				t.Helper()
				_, err := engine.Up(t.Context(), stack, createOptions)
				return err
			},
		},
		{
			name: "apply of a plan",
			create: func(t *testing.T, engine *Engine, stack Stack) error {
				t.Helper()
				reviewedPlan, err := engine.PlanUp(t.Context(), stack, createOptions)
				if err != nil {
					t.Fatal(err)
				}
				_, err = engine.Apply(t.Context(), stack, reviewedPlan, ApplyOptions{})
				return err
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			// Given a stack whose last upgrade was killed, and ended
			world := newFakeWorld(t)
			recordsStore := memory.New(nil)
			stack := Stack{
				Manifest: decodeManifest(t, manifestWithoutAPI),
				Records:  recordsStore,
			}
			if _, err := world.engine.Up(t.Context(), stack, UpOptions{}); err != nil {
				t.Fatal(err)
			}
			recordKilledRun(t, world, recordsStore, "database", "16.2.0", "01KILLED", "upgrade")
			addRunObject(world, "database", "01KILLED", "upgrade", driver.StateExited, driver.Exit{})
			formerDocument := string(recordsStore.Document())

			// When it is created
			err := test.create(t, world.engine, stack)

			// Then it is refused, and the records are the same
			if !errors.Is(err, errdefs.ErrAlreadyExists) {
				t.Errorf("expected error %v, got %v", errdefs.ErrAlreadyExists, err)
			}
			if document := string(recordsStore.Document()); document != formerDocument {
				t.Errorf("expected the same records, got %s", document)
			}
		})
	}
}

// The bundle of web is not published yet: only an up of web needs it.
func TestUpOneInstallationOfAnIncompleteStack(t *testing.T) {
	world := newFakeWorld(t)
	stack := Stack{
		Manifest: decodeManifest(t, shopManifest+"  - name: web\n    bundle: {version: 9.9.9}\n"),
	}

	_, err := world.engine.Up(t.Context(), stack, UpOptions{Installations: []string{"database"}})
	if err != nil {
		t.Errorf("expected database installed, got %v", err)
	}
}

// A volume that is created again loses its data.
func TestUpChangedVolumeOptions(t *testing.T) {
	world := newFakeWorld(t)
	volumeHash := "sha256:one"
	world.engine.renderer = resourceRenderer{func(installationName string, _ load.Bundle) load.BundleResources {
		return load.BundleResources{
			ServiceNames: []string{installationName},
			Volumes:      []target.Volume{{Name: "shop_shared", Hash: volumeHash}},
		}
	}}
	stack := Stack{Manifest: decodeManifest(t, shopManifest)}
	if _, err := world.engine.Up(t.Context(), stack, UpOptions{}); err != nil {
		t.Fatal(err)
	}

	volumeHash = "sha256:two"
	_, err := world.engine.Up(t.Context(), stack, UpOptions{})
	if err == nil {
		t.Error("expected the changed volume to be refused, got no error")
	}
	if removedVolumes := world.target.RemovedVolumes(); len(removedVolumes) > 0 {
		t.Errorf("expected no volume removed, got %v", removedVolumes)
	}
}

// Two bundles use the same name for a volume of their own. An up of one of them says it,
// as an up of the whole stack does.
func TestUpVolumeDeclaredByTwoBundles(t *testing.T) {
	const expectedError = "volume shop_data is also declared by "
	world := newFakeWorld(t)
	world.engine.renderer = resourceRenderer{func(installationName string, _ load.Bundle) load.BundleResources {
		return load.BundleResources{
			ServiceNames:   []string{installationName},
			UnnamedVolumes: []string{"shop_data"},
		}
	}}
	stack := Stack{Manifest: decodeManifest(t, shopManifest)}

	_, err := world.engine.Up(t.Context(), stack, UpOptions{})
	checkErrorContains(t, err, expectedError)

	if _, err := world.engine.Up(t.Context(), stack, UpOptions{Installations: []string{"database"}}); err != nil {
		t.Fatal(err)
	}
	_, err = world.engine.Up(t.Context(), stack, UpOptions{Installations: []string{"api"}})
	checkErrorContains(t, err, expectedError)
}

const vendorBundleWithPurgeJSON = `{
  "definitions": {
    "text": {"type": "string"}
  },
  "parameters": {
    "size": {
      "definition": "text",
      "required": true,
      "destination": {"env": "SIZE"}
    },
    "purge": {
      "definition": "text",
      "required": true,
      "destination": {"env": "PURGE"},
      "applyTo": ["uninstall"]
    }
  }
}`

// No run was given the parameter that only the uninstall takes, so the records do not
// have it.
func TestUpDroppedInstallationWithUninstallParameter(t *testing.T) {
	// Given an installed vendor, which the manifest drops
	world := newFakeWorld(t)
	pushForeignBundle(t, world, "vendor", "1.0.0", decodeBundleDocument(t, vendorBundleWithPurgeJSON))
	world.driver.RegisterProgram("registry.example.com/shop/vendor:1.0.0-installer", succeedInstaller)
	recordsStore := memory.New(nil)
	stackWithVendor := Stack{
		Manifest: decodeManifest(t, manifestWithoutAPI+"  - {name: vendor, bundle: {version: 1.0.0}, parameters: {size: small}}\n"),
		Records:  recordsStore,
	}
	if _, err := world.engine.Up(t.Context(), stackWithVendor, UpOptions{}); err != nil {
		t.Fatal(err)
	}
	stackWithoutVendor := Stack{
		Manifest: decodeManifest(t, manifestWithoutAPI),
		Records:  recordsStore,
	}
	actionCount := len(world.listActions())

	// When nobody gives the parameter, then nothing runs
	_, err := world.engine.Up(t.Context(), stackWithoutVendor, UpOptions{})
	checkErrorContains(t, err, "parameter purge is required to uninstall")
	if strings.Contains(err.Error(), "size") {
		t.Errorf("expected no error about size, which is recorded, got %v", err)
	}
	checkActions(t, world.listActions()[actionCount:])

	// When the command gives it, then the uninstall gets it with what is recorded
	purgeInputs := manifest.CallerInputs{
		Parameters: map[string]manifest.Value{"purge": manifest.NewLiteralValue("all")},
	}
	if _, err := world.engine.Up(t.Context(), stackWithoutVendor, UpOptions{CallerInputs: purgeInputs}); err != nil {
		t.Fatal(err)
	}
	uninstallEnvironment := world.getLastEnvironment(t, "uninstall vendor")
	if uninstallEnvironment["PURGE"] != "all" {
		t.Errorf("expected PURGE=all, got %v", uninstallEnvironment)
	}
	if uninstallEnvironment["SIZE"] != "small" {
		t.Errorf("expected SIZE=small, got %v", uninstallEnvironment)
	}
}

const storeBundleJSON = `{
  "definitions": {
    "text": {"type": "string"}
  },
  "actions": {
    "io.cnab.status": {"modifies": false}
  },
  "outputs": {
    "status": {
      "definition": "text",
      "path": "/cnab/app/outputs/status",
      "applyTo": ["io.cnab.status"]
    }
  }
}`

// The records name the bundle that ran last, which the uninstall needs. If the installer
// of the new version never ran, that is the former one.
func TestUpFailedUpgradeToAnotherVersion(t *testing.T) {
	tests := map[string]struct {
		isNewImageMissing  bool
		expectedVersion    string
		expectedStatus     string
		expectedNode       string
		expectedLastAction string
	}{
		"installer fails": {
			expectedVersion:    "2.0.0",
			expectedStatus:     "Ready: 2.0.0 answers",
			expectedNode:       "installation:store upgrade last upgrade failed",
			expectedLastAction: "uninstall 2.0.0",
		},
		"image cannot be pulled": {
			isNewImageMissing:  true,
			expectedVersion:    "1.0.0",
			expectedStatus:     "Ready: 1.0.0 answers",
			expectedNode:       "installation:store upgrade bundle 1.0.0 → 2.0.0",
			expectedLastAction: "uninstall 1.0.0",
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			// Given a store whose upgrade fails
			world := newFakeWorld(t)
			var actions []string
			for _, version := range []string{"1.0.0", "2.0.0"} {
				pushForeignBundle(t, world, "store", version, decodeBundleDocument(t, storeBundleJSON))
				if version == "2.0.0" && test.isNewImageMissing {
					continue
				}
				world.driver.RegisterProgram("registry.example.com/shop/store:"+version+"-installer", func(_ context.Context, operation driver.Operation, _ event.Sink) driver.Exit {
					actions = append(actions, operation.Action+" "+version)
					if operation.Action == "upgrade" {
						return driver.Exit{Code: 1}
					}
					status := `{"status":"Ready","message":"` + version + ` answers"}`
					return driver.Exit{
						Outputs: map[string][]byte{"status": []byte(status)},
					}
				})
			}
			recordsStore := memory.New(nil)
			formerStack := Stack{
				Manifest: decodeManifest(t, manifestWithoutAPI+"  - {name: store, bundle: {version: 1.0.0}}\n"),
				Records:  recordsStore,
			}
			newStack := Stack{
				Manifest: decodeManifest(t, manifestWithoutAPI+"  - {name: store, bundle: {version: 2.0.0}}\n"),
				Records:  recordsStore,
			}
			if _, err := world.engine.Up(t.Context(), formerStack, UpOptions{}); err != nil {
				t.Fatal(err)
			}
			if _, err := world.engine.Up(t.Context(), newStack, UpOptions{}); err == nil {
				t.Fatal("expected the upgrade to fail, got no error")
			}

			// Then the status shows the version whose installer ran last, and asks it
			report, err := world.engine.GetStatus(t.Context(), newStack, StatusOptions{Installations: []string{"store"}})
			if err != nil {
				t.Fatal(err)
			}
			storeStatus := report.Installations[0]
			if storeStatus.Bundle.Version != test.expectedVersion {
				t.Errorf("expected version %s, got %s", test.expectedVersion, storeStatus.Bundle.Version)
			}
			if storeStatus.LastRun.Action != "upgrade" {
				t.Errorf("expected an upgrade as the last run, got %s", storeStatus.LastRun.Action)
			}
			if storeStatus.LastRun.Status != records.Failed {
				t.Errorf("expected the last run failed, got %s", storeStatus.LastRun.Status)
			}
			statusAnswer := world.getStatusAnswer(t, newStack, "store", manifest.CallerInputs{})
			if statusAnswer != test.expectedStatus {
				t.Errorf("expected status %q, got %q", test.expectedStatus, statusAnswer)
			}

			// And the next up upgrades it again
			nextPlan, err := world.engine.PlanUp(t.Context(), newStack, UpOptions{})
			if err != nil {
				t.Fatal(err)
			}
			nodes := plantest.FormatNodes(nextPlan)
			if !slices.Contains(nodes, test.expectedNode) {
				t.Errorf("expected node %q, got %q", test.expectedNode, nodes)
			}

			// And that version uninstalls it
			if _, err := world.engine.Down(t.Context(), newStack, DownOptions{}); err != nil {
				t.Errorf("expected the store uninstalled, got %v", err)
			}
			if lastAction := actions[len(actions)-1]; lastAction != test.expectedLastAction {
				t.Errorf("expected %q as the last action, got %q", test.expectedLastAction, lastAction)
			}
		})
	}
}
