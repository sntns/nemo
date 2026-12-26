package engine

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/orchestrator"
	"github.com/sntns/nemo/next/pkg/orchestrator/orchestratortest"
	"github.com/sntns/nemo/next/pkg/plan/plantest"
	"github.com/sntns/nemo/next/pkg/records"
	"github.com/sntns/nemo/next/pkg/records/memory"
	"github.com/sntns/nemo/next/pkg/target"
)

func newVolume(name string) target.Volume {
	return target.Volume{Name: name}
}

// addInstallationVolume adds a volume that the services of an installation of shop created.
func (w *fakeWorld) addInstallationVolume(installationName, volumeName string) {
	w.target.AddInstallationVolume("shop", installationName, newVolume(volumeName))
}

// A down deletes volumes only if it is asked to, and only those with the label of the stack.
func TestDownRemoveVolumes(t *testing.T) {
	tests := []struct {
		name            string
		removeVolumes   bool
		expectedPlanned bool
		expectedRemoved []string
	}{
		{
			name: "not asked",
		},
		{
			name:            "asked",
			removeVolumes:   true,
			expectedPlanned: true,
			expectedRemoved: []string{"shop_database_data"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// Given a volume of the stack, one of nobody, and one of another stack
			world := newFakeWorld(t)
			shop := Stack{Manifest: decodeManifest(t, shopManifest), RecordsBackend: memory.New(nil)}
			if _, err := world.engine.Up(t.Context(), shop, UpOptions{}); err != nil {
				t.Fatal(err)
			}
			world.addInstallationVolume("database", "shop_database_data")
			world.target.AddVolume("", newVolume("shop_mine"))
			world.target.AddVolume("blog", newVolume("shop_blog"))

			// When the stack goes down
			downPlan, err := world.engine.PlanDown(t.Context(), shop, DownOptions{RemoveVolumes: tc.removeVolumes})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := world.engine.Apply(t.Context(), shop, downPlan, ApplyOptions{}); err != nil {
				t.Fatal(err)
			}

			// Then only the one of the stack is removed
			_, isPlanned := downPlan.Node("volume:shop_database_data")
			if isPlanned != tc.expectedPlanned {
				t.Errorf("expected shop_database_data in the plan: %v, got %q", tc.expectedPlanned, plantest.FormatNodes(downPlan))
			}
			if removedVolumes := world.target.RemovedVolumes(); !slices.Equal(removedVolumes, tc.expectedRemoved) {
				t.Errorf("expected the volumes %q removed, got %q", tc.expectedRemoved, removedVolumes)
			}
		})
	}
}

// No later command gives back a volume: a down that stops before its end deletes none.
func TestDownRemoveVolumesThatStops(t *testing.T) {
	tests := []struct {
		name string
		// isCanceled is true if the down is canceled during the uninstall of database. If not,
		// that uninstall fails.
		isCanceled     bool
		expectedStatus event.Status
	}{
		{
			name:           "canceled",
			isCanceled:     true,
			expectedStatus: event.Canceled,
		},
		{
			name:           "failed uninstall",
			expectedStatus: event.NotRun,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// Given a stack with a volume, whose database does not uninstall
			world := newFakeWorld(t)
			shop := Stack{Manifest: decodeManifest(t, shopManifest), RecordsBackend: memory.New(nil)}
			if _, err := world.engine.Up(t.Context(), shop, UpOptions{}); err != nil {
				t.Fatal(err)
			}
			world.addInstallationVolume("api", "shop_uploads")
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			world.driver.RegisterProgram("registry.example.com/shop/database:16.2.0-installer", func(ctx context.Context, _ driver.Operation, _ event.Sink) driver.Exit {
				if tc.isCanceled {
					cancel()
					<-ctx.Done()
				}
				return driver.Exit{Code: 143}
			})

			// When the stack goes down, then the volume stays
			result, err := world.engine.Down(ctx, shop, DownOptions{RemoveVolumes: true})
			if err == nil {
				t.Fatal("expected an error: database is not uninstalled")
			}
			if !world.target.HasVolume("shop_uploads") {
				t.Fatalf("expected shop_uploads still there, got the calls %v", world.target.Calls())
			}
			lastNode := result.Nodes[len(result.Nodes)-1]
			if lastNode.ID != "volume:shop_uploads" {
				t.Errorf("expected the volume to be the last node, got %s", lastNode.ID)
			}
			if lastNode.Status != tc.expectedStatus {
				t.Errorf("expected the volume %s, got %s", tc.expectedStatus, lastNode.Status)
			}

			// When the next down succeeds, then the volume is removed
			world.driver.RegisterProgram("registry.example.com/shop/database:16.2.0-installer", func(context.Context, driver.Operation, event.Sink) driver.Exit {
				return driver.Exit{}
			})
			if _, err := world.engine.Down(t.Context(), shop, DownOptions{RemoveVolumes: true}); err != nil {
				t.Fatal(err)
			}
			if world.target.HasVolume("shop_uploads") {
				t.Errorf("expected shop_uploads removed, got the calls %v", world.target.Calls())
			}
		})
	}
}

// volumeFailingOrchestrator is an orchestrator that removes no volume while one of its nodes
// is down.
type volumeFailingOrchestrator struct {
	*orchestratortest.FakeOrchestrator
	isNodeDown *bool
}

func (o volumeFailingOrchestrator) RemoveVolume(ctx context.Context, volumeName string) error {
	if *o.isNodeDown {
		return errors.New("node b does not answer")
	}
	return o.FakeOrchestrator.RemoveVolume(ctx, volumeName)
}

// The next down still has the volume in its plan.
func TestDownRemoveVolumesAfterFailedRemoval(t *testing.T) {
	// Given a stack with a volume, on a target with a node that is down
	world := newFakeWorld(t)
	isNodeDown := true
	world.wrapOrchestrator(func(opened *orchestratortest.FakeOrchestrator) orchestrator.Orchestrator {
		return volumeFailingOrchestrator{FakeOrchestrator: opened, isNodeDown: &isNodeDown}
	})
	shop := Stack{Manifest: decodeManifest(t, shopManifest), RecordsBackend: memory.New(nil)}
	if _, err := world.engine.Up(t.Context(), shop, UpOptions{}); err != nil {
		t.Fatal(err)
	}
	world.addInstallationVolume("database", "shop_database_data")

	// When the volume cannot be removed, then the down fails, and the records say so
	_, err := world.engine.Down(t.Context(), shop, DownOptions{RemoveVolumes: true})
	if err == nil {
		t.Fatal("expected an error: the volume is not removed")
	}
	if !strings.Contains(err.Error(), "node b") {
		t.Errorf("expected the error of the node, got %v", err)
	}
	stackRecords, _, err := world.engine.GetRecords(t.Context(), shop)
	if err != nil {
		t.Fatal(err)
	}
	if stackRecords.LastOperation.Status != records.Failed {
		t.Errorf("expected the down recorded failed, got %+v", stackRecords.LastOperation)
	}

	// When the node is back, then the next down removes the volume
	isNodeDown = false
	if _, err := world.engine.Down(t.Context(), shop, DownOptions{RemoveVolumes: true}); err != nil {
		t.Fatal(err)
	}
	if world.target.HasVolume("shop_database_data") {
		t.Errorf("expected shop_database_data removed, got the calls %v", world.target.Calls())
	}
}
