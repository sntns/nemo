package engine

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/sntns/nemo/next/internal/load"
	"github.com/sntns/nemo/next/pkg/bundle"
	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/driver/drivertest"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/manifest"
	"github.com/sntns/nemo/next/pkg/orchestrator"
	"github.com/sntns/nemo/next/pkg/orchestrator/orchestratortest"
	"github.com/sntns/nemo/next/pkg/plugin"
	"github.com/sntns/nemo/next/pkg/records"
	"github.com/sntns/nemo/next/pkg/records/file"
	"github.com/sntns/nemo/next/pkg/source"
)

const shopManifest = `
schemaVersion: 1
name: shop
target:
  orchestrator: swarm
remote: docker://registry.example.com/shop/{{.Component}}:{{.Version}}
installations:
  - name: database
    bundle:
      version: 16.2.0
  - name: api
    bundle:
      version: 1.4.0
    parameters:
      log-level: info
`

const manifestWithoutAPI = `
schemaVersion: 1
name: shop
target:
  orchestrator: swarm
remote: docker://registry.example.com/shop/{{.Component}}:{{.Version}}
installations:
  - name: database
    bundle:
      version: 16.2.0
`

// otherTargetID is a second target, beside testTargetID.
var otherTargetID = records.TargetID{Kind: "swarm", ID: "another"}

// fakeWorld is an engine whose driver, target and registry are in memory. Its records
// are files, in a home of its own.
type fakeWorld struct {
	engine  *Engine
	driver  *drivertest.FakeDriver
	target  *orchestratortest.FakeTarget
	bundles *fakeRegistry
	events  *event.Recorder
	// statuses are what io.cnab.status answers, by installation.
	statuses map[string]string
	// buildCount counts the builds of the local bundles: each build gives another digest.
	buildCount int
}

func newFakeWorld(t *testing.T) *fakeWorld {
	world := &fakeWorld{
		driver:   drivertest.NewFakeDriver(),
		target:   orchestratortest.NewFakeTarget(records.TargetID{Kind: "swarm", ID: "k2x9"}),
		bundles:  newShopRegistry(t),
		events:   &event.Recorder{},
		statuses: map[string]string{"database": "Ready"},
	}

	world.driver.RegisterProgram("registry.example.com/shop/database:16.2.0-installer", func(_ context.Context, operation driver.Operation, _ event.Sink) driver.Exit {
		if operation.Action == "io.cnab.status" {
			status := `{"status":"` + world.statuses["database"] + `","message":"shop_database 1/1 running"}`
			return driver.Exit{
				Outputs: map[string][]byte{"status": []byte(status)},
			}
		}
		return driver.Exit{
			Outputs: map[string][]byte{"url": []byte("postgres://shop_database:5432")},
		}
	})
	world.driver.RegisterProgram("registry.example.com/shop/api:1.4.0-installer", func(_ context.Context, operation driver.Operation, events event.Sink) driver.Exit {
		databaseURL := operation.Environment["DB_URL"]
		events.Emit(event.Event{
			Kind: event.Log,
			Text: "\x1b[32mapi\x1b[0m talks to " + databaseURL,
		})
		if operation.Action != "uninstall" && databaseURL == "" {
			return driver.Exit{Code: 1, Message: "no DB_URL"}
		}
		return driver.Exit{}
	})
	world.driver.SetDeployFunc(func(operation driver.Operation) {
		if operation.Access == nil {
			return
		}
		if operation.Action == "uninstall" {
			world.target.UninstallInstallation(operation.Stack, operation.Installation)
			return
		}
		world.target.DeployInstallation(operation.Stack, operation.Installation)
	})

	engine, err := New(
		WithPlugins(Plugins{
			Drivers:       driver.Factories{"docker": world.driver.Open},
			Bundles:       bundle.NewStaticFactory(world.bundles),
			ValueStore:    &source.HostStore{},
			Orchestrators: orchestrator.Factories{"swarm": world.target.Open},
			Records:       records.BackendFactories{file.Scheme: file.Open},
		}),
		WithHome(t.TempDir()),
		WithEvents(world.events),
	)
	if err != nil {
		t.Fatal(err)
	}
	world.engine = engine
	return world
}

// wrapOrchestrator changes how the target answers the engine.
func (w *fakeWorld) wrapOrchestrator(wrap func(*orchestratortest.FakeOrchestrator) orchestrator.Orchestrator) {
	w.engine.plugins.Orchestrators = orchestrator.Factories{
		"swarm": func(config plugin.Config) (orchestrator.Orchestrator, error) {
			return wrap(w.target.OpenStack(config.Stack)), nil
		},
	}
}

// setTarget makes a target the one that the manifests reach.
func (w *fakeWorld) setTarget(newTarget *orchestratortest.FakeTarget) {
	w.engine.plugins.Orchestrators = orchestrator.Factories{"swarm": newTarget.Open}
}

// replaceTarget makes the manifests reach another target, empty, and returns it.
func replaceTarget(w *fakeWorld, targetID records.TargetID) *orchestratortest.FakeTarget {
	newTarget := orchestratortest.NewFakeTarget(targetID)
	w.setTarget(newTarget)
	return newTarget
}

// listActions returns every action that an installer ran, in order, as
// "install database". The actions that modify nothing are there too.
func (w *fakeWorld) listActions() []string {
	var actions []string
	for _, operation := range w.driver.Operations() {
		actions = append(actions, operation.Action+" "+operation.Installation)
	}
	return actions
}

// listActionsByTarget returns the actions that ran, as "install database on k2x9",
// without the first skippedCount ones.
func (w *fakeWorld) listActionsByTarget(skippedCount int) []string {
	var actions []string
	for _, operation := range w.driver.Operations()[skippedCount:] {
		actions = append(actions, operation.Action+" "+operation.Installation+" on "+operation.Target.ID)
	}
	return actions
}

// getLastEnvironment returns the environment of the last run of an action, named as
// "install database".
func (w *fakeWorld) getLastEnvironment(t *testing.T, expectedAction string) map[string]string {
	t.Helper()
	for _, operation := range slices.Backward(w.driver.Operations()) {
		if operation.Action+" "+operation.Installation == expectedAction {
			return operation.Environment
		}
	}
	t.Fatalf("expected %s to run, got %v", expectedAction, w.listActions())
	return nil
}

func decodeManifest(t *testing.T, text string) *manifest.Manifest {
	t.Helper()
	decodedManifest, err := manifest.Decode([]byte(text), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return decodedManifest
}

func loadStackRecords(t *testing.T, w *fakeWorld, stack Stack) *records.StackRecords {
	t.Helper()
	stackRecords, _, err := w.engine.GetRecords(t.Context(), stack)
	if err != nil {
		t.Fatal(err)
	}
	return stackRecords
}

// resourceRenderer is a renderer that calls a function to know the resources of a bundle.
type resourceRenderer struct {
	newResources func(bundleName string, bundle load.Bundle) load.BundleResources
}

func (r resourceRenderer) Render(request load.RenderRequest) (load.BundleResources, error) {
	return r.newResources(request.Bundle.Document.Name, request.Bundle), nil
}

func succeedInstaller(context.Context, driver.Operation, event.Sink) driver.Exit {
	return driver.Exit{}
}

func checkActions(t *testing.T, actions []string, expectedActions ...string) {
	t.Helper()
	if !slices.Equal(actions, expectedActions) {
		t.Errorf("expected actions %v, got %v", expectedActions, actions)
	}
}

func checkErrorContains(t *testing.T, err error, expectedText string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected an error with %q, got none", expectedText)
	}
	if !strings.Contains(err.Error(), expectedText) {
		t.Errorf("expected an error with %q, got %v", expectedText, err)
	}
}
