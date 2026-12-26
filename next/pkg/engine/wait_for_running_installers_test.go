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
	"github.com/sntns/nemo/next/pkg/plan"
	"github.com/sntns/nemo/next/pkg/plan/plantest"
)

// The installer of a killed nemo still runs. A command that acts on its installation waits
// for it, as for the lock, and goes on from how it ended.
func TestWaitForRunningInstaller(t *testing.T) {
	tests := []struct {
		name          string
		runCommand    func(ctx context.Context, engine *Engine, shop Stack) error
		expectedWait  bool
		expectedError error
	}{
		{
			name: "up",
			runCommand: func(ctx context.Context, engine *Engine, shop Stack) error {
				_, err := engine.Up(ctx, shop, UpOptions{})
				return err
			},
			expectedWait: true,
		},
		{
			name: "down",
			runCommand: func(ctx context.Context, engine *Engine, shop Stack) error {
				_, err := engine.Down(ctx, shop, DownOptions{})
				return err
			},
			expectedWait: true,
		},
		{
			name: "plan of an up",
			runCommand: func(ctx context.Context, engine *Engine, shop Stack) error {
				_, err := engine.PlanUp(ctx, shop, UpOptions{})
				return err
			},
			expectedWait: true,
		},
		{
			name: "up of another installation",
			runCommand: func(ctx context.Context, engine *Engine, shop Stack) error {
				_, err := engine.Up(ctx, shop, UpOptions{Installations: []string{"database"}})
				return err
			},
		},
		{
			name: "up that must create the stack",
			runCommand: func(ctx context.Context, engine *Engine, shop Stack) error {
				_, err := engine.Up(ctx, shop, UpOptions{CreateOnly: true})
				return err
			},
			expectedError: errdefs.ErrAlreadyExists,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// Given an upgrade of api that ends in 50 ms
			world := newFakeWorld(t)
			shop := Stack{Manifest: decodeManifest(t, shopManifest)}
			if _, err := world.engine.Up(t.Context(), shop, UpOptions{}); err != nil {
				t.Fatal(err)
			}
			addRunObject(world, "api", "01RUNNING", "upgrade", driver.StateRunning, driver.Exit{})
			runReference := driver.RunReference{
				Stack:        "shop",
				Installation: "api",
				RunID:        "01RUNNING",
				Target:       testTargetID,
			}
			endOfRun := time.AfterFunc(50*time.Millisecond, func() {
				_, _ = world.driver.Stop(context.Background(), runReference)
			})
			defer endOfRun.Stop()
			eventCountBefore := len(world.events.Events())

			// When the command runs
			err := tc.runCommand(t.Context(), world.engine, shop)

			// Then it says that it waits, if it does
			if !errors.Is(err, tc.expectedError) {
				t.Fatalf("expected the error %v, got %v", tc.expectedError, err)
			}
			commandEvents := world.events.Events()[eventCountBefore:]
			hasWaited := slices.ContainsFunc(commandEvents, func(emittedEvent event.Event) bool {
				return emittedEvent.Action == event.ActionWait &&
					emittedEvent.Resource == "installers:shop" &&
					strings.HasPrefix(emittedEvent.Text, "the upgrade of api is still running (nemo-run.shop.api.")
			})
			if hasWaited != tc.expectedWait {
				t.Errorf("expected it to wait: %v, got %v", tc.expectedWait, hasWaited)
			}
		})
	}
}

// A plan takes no lock, so it may wait for the installer of an up that still runs. That up
// records how it ended, and removes its run object: the plan must read the records again.
func TestPlanUpReadsTheRecordsAgainAfterItWaited(t *testing.T) {
	// Given an up whose installer of api runs until it is released
	world := newFakeWorld(t)
	shop := Stack{Manifest: decodeManifest(t, shopManifest)}
	installerStarted := make(chan struct{})
	releaseInstaller := make(chan struct{})
	world.driver.RegisterProgram("registry.example.com/shop/api:1.4.0-installer", func(context.Context, driver.Operation, event.Sink) driver.Exit {
		close(installerStarted)
		<-releaseInstaller
		return driver.Exit{}
	})
	upError := make(chan error, 1)
	go func() {
		_, err := world.engine.Up(t.Context(), shop, UpOptions{})
		upError <- err
	}()
	<-installerStarted

	// When a plan waits for that installer, which ends then, and the up with it
	planEvents := event.SinkFunc(func(emittedEvent event.Event) {
		if emittedEvent.Action != event.ActionWait || emittedEvent.Status != event.Working {
			return
		}
		close(releaseInstaller)
		if err := <-upError; err != nil {
			t.Error(err)
		}
	})
	upPlan, err := world.engine.PlanUp(t.Context(), shop, UpOptions{Events: planEvents, Policy: plan.PolicyOnChange})
	if err != nil {
		t.Fatal(err)
	}

	// Then there is nothing to do, and nothing to say
	if nodes := plantest.FormatNodes(upPlan); len(nodes) > 0 {
		t.Errorf("expected nothing to do, got %q", nodes)
	}
	if len(upPlan.Notes) > 0 {
		t.Errorf("expected no note, got %v", upPlan.Notes)
	}
}
