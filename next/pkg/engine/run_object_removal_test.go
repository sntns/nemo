package engine

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/driver/drivertest"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/manifest"
	"github.com/sntns/nemo/next/pkg/plan"
	"github.com/sntns/nemo/next/pkg/plugin"
)

// undeletableRunDriver cannot remove the run object of one action of database.
type undeletableRunDriver struct {
	*drivertest.FakeDriver
	undeletableAction string
	events            event.Sink
}

func (d *undeletableRunDriver) Remove(ctx context.Context, runReference driver.RunReference) error {
	runObjects, err := d.List(ctx, runReference.Stack, runReference.Target)
	if err != nil {
		return err
	}
	isUndeletable := slices.ContainsFunc(runObjects, func(runObject driver.RunObject) bool {
		return runObject.RunReference == runReference && runObject.Installation == "database" && runObject.Action == d.undeletableAction
	})
	if isUndeletable {
		return errors.New("Error response from daemon: device or resource busy")
	}
	return d.FakeDriver.Remove(ctx, runReference)
}

// Start emits a step of its own, as a driver that pulls the image.
func (d *undeletableRunDriver) Start(ctx context.Context, operation driver.Operation) error {
	pullStep := event.Event{
		RunID:    operation.RunID,
		Action:   "pull",
		Resource: "image:" + operation.Installation,
	}
	err := event.RunStep(d.events, pullStep, func() error { return nil })
	if err != nil {
		return err
	}
	return d.FakeDriver.Start(ctx, operation)
}

func newWorldWithUndeletableRun(t *testing.T, undeletableAction string) *fakeWorld {
	world := newFakeWorld(t)
	world.engine.plugins.Drivers["docker"] = func(config plugin.Config) (driver.Driver, error) {
		return &undeletableRunDriver{
			FakeDriver:        world.driver,
			undeletableAction: undeletableAction,
			events:            config.Events,
		}, nil
	}
	return world
}

// checkRemovalWarning checks that one warning says that the run object of database stays,
// and that it is on this node.
func checkRemovalWarning(t *testing.T, emittedEvents []event.Event, expectedNodeID string) {
	t.Helper()
	var warnings []event.Event
	for _, emittedEvent := range emittedEvents {
		if emittedEvent.Kind == event.Warning && strings.Contains(emittedEvent.Text, "resource busy") {
			warnings = append(warnings, emittedEvent)
		}
	}
	if len(warnings) != 1 {
		t.Fatalf("expected one warning, got %+v in %+v", warnings, emittedEvents)
	}
	if warnings[0].NodeID != expectedNodeID {
		t.Errorf("expected the warning on node %s, got %+v", expectedNodeID, warnings[0])
	}
	if warnings[0].RunID == "" {
		t.Errorf("expected the run in the warning, got %+v", warnings[0])
	}
	if !strings.Contains(warnings[0].Text, "database") {
		t.Errorf("expected database in the warning, got %q", warnings[0].Text)
	}
}

func TestRunObjectThatCannotBeRemoved(t *testing.T) {
	// The install is done: what depends on it runs.
	t.Run("after an install", func(t *testing.T) {
		world := newWorldWithUndeletableRun(t, "install")
		stack := Stack{Manifest: decodeManifest(t, shopManifest)}

		if _, err := world.engine.Up(t.Context(), stack, UpOptions{}); err != nil {
			t.Fatal(err)
		}

		checkRemovalWarning(t, world.events.Events(), "installation:database")
		checkActions(t, world.listActions(), "install database", "install api")
	})

	// The name of the run object is taken: no other installer of database can start.
	t.Run("after a killed upgrade", func(t *testing.T) {
		world := newWorldWithUndeletableRun(t, "upgrade")
		stack := Stack{Manifest: decodeManifest(t, shopManifest)}
		if _, err := world.engine.Up(t.Context(), stack, UpOptions{}); err != nil {
			t.Fatal(err)
		}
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
		world.driver.AddRunObject(killedUpgrade, driver.Exit{})
		eventCount := len(world.events.Events())

		_, err := world.engine.Up(t.Context(), stack, UpOptions{})

		checkRemovalWarning(t, world.events.Events()[eventCount:], "installation:database")
		checkErrorContains(t, err, "database")
		checkErrorContains(t, err, "is still on the target")
	})

	t.Run("after a status", func(t *testing.T) {
		world := newWorldWithUndeletableRun(t, "io.cnab.status")
		stack := Stack{Manifest: decodeManifest(t, shopManifest)}
		if _, err := world.engine.Up(t.Context(), stack, UpOptions{Policy: plan.PolicyOnChange}); err != nil {
			t.Fatal(err)
		}
		eventCount := len(world.events.Events())

		statusAnswer := world.getStatusAnswer(t, stack, "database", manifest.CallerInputs{})

		expectedAnswer := "Ready: shop_database 1/1 running"
		if statusAnswer != expectedAnswer {
			t.Errorf("expected status %q, got %q", expectedAnswer, statusAnswer)
		}
		checkRemovalWarning(t, world.events.Events()[eventCount:], "status:database")
	})
}
