package engine

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/orchestrator"
	"github.com/sntns/nemo/next/pkg/plugin"
	"github.com/sntns/nemo/next/pkg/records/memory"
)

// The services of nemo 0.21 have the label of the stack, and none for the installation.
// Neither an up nor a down touches them.
func TestServicesOfFormerNemo(t *testing.T) {
	world := newFakeWorld(t)
	world.target.AddService("shop", orchestrator.Service{Name: "api", State: "running"}, "")
	recordsStore := memory.New(nil)
	stack := Stack{
		Manifest: decodeManifest(t, shopManifest),
		Records:  recordsStore,
	}
	const expectedError = "services api of the stack are on swarm k2x9, but this version of nemo did not install them. If nemo 0.21 or earlier did, first run nemo down with that version. Otherwise, remove them"

	_, upError := world.engine.Up(t.Context(), stack, UpOptions{})
	if !errors.Is(upError, errdefs.ErrPrecondition) {
		t.Errorf("expected error %v, got %v", errdefs.ErrPrecondition, upError)
	}
	checkErrorContains(t, upError, expectedError)

	_, downError := world.engine.Down(t.Context(), stack, DownOptions{})
	if !errors.Is(downError, errdefs.ErrPrecondition) {
		t.Errorf("expected error %v, got %v", errdefs.ErrPrecondition, downError)
	}
	checkErrorContains(t, downError, expectedError)

	if recordsStore.Document() != nil {
		t.Errorf("expected no records written, got %s", recordsStore.Document())
	}
}

// The services of the stack run on the target, and the records do not have it: they were
// removed, or they are elsewhere.
func TestServicesOfUnrecordedStack(t *testing.T) {
	tests := map[string]struct {
		runsInstallersOutsideTarget bool
	}{
		"installers on the target":      {runsInstallersOutsideTarget: false},
		"installers outside the target": {runsInstallersOutsideTarget: true},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			// Given the services of a stack that no record has
			world := newFakeWorld(t)
			if test.runsInstallersOutsideTarget {
				world.engine.plugins.Drivers = driver.Factories{
					"docker": func(plugin.Config) (driver.Driver, error) {
						return clusterDriver{world.driver}, nil
					},
				}
			}
			for _, installationName := range []string{"api", "database"} {
				world.target.AddService("shop", orchestrator.Service{
					Installation: installationName,
					Name:         "shop_" + installationName,
					State:        "running",
				}, "")
			}
			recordsStore := memory.New(nil)
			stack := Stack{
				Manifest: decodeManifest(t, shopManifest),
				Records:  recordsStore,
			}

			// Then a down is refused: it knows no bundle that uninstalls them
			_, err := world.engine.Down(t.Context(), stack, DownOptions{})
			if !errors.Is(err, errdefs.ErrPrecondition) {
				t.Errorf("expected error %v, got %v", errdefs.ErrPrecondition, err)
			}
			checkErrorContains(t, err, "services of api, database are running on swarm k2x9")
			if recordsStore.Document() != nil {
				t.Errorf("expected no records written, got %s", recordsStore.Document())
			}

			// And the status shows them
			report, err := world.engine.GetStatus(t.Context(), stack, StatusOptions{})
			if err != nil {
				t.Fatal(err)
			}
			if len(report.Services) != 2 {
				t.Errorf("expected two services, got %+v", report.Services)
			}
			if !strings.Contains(report.Note, "no records found for stack shop") {
				t.Errorf("expected a note about the records, got %q", report.Note)
			}

			// And an up warns before it installs
			if _, err := world.engine.Up(t.Context(), stack, UpOptions{}); err != nil {
				t.Fatal(err)
			}
			emittedEvents := world.events.Events()
			warningIndex := slices.IndexFunc(emittedEvents, func(emittedEvent event.Event) bool {
				return emittedEvent.Kind == event.Warning && strings.Contains(emittedEvent.Text, "no installation is recorded here, but services of api, database are running on")
			})
			installIndex := slices.IndexFunc(emittedEvents, func(emittedEvent event.Event) bool {
				return emittedEvent.Kind == event.Step && emittedEvent.Action == "install"
			})
			if warningIndex < 0 {
				t.Error("expected a warning about the services, got none")
			}
			if warningIndex > installIndex {
				t.Errorf("expected the warning before the install, got event %d after event %d", warningIndex, installIndex)
			}

			// And the next up does not warn: the stack is recorded
			nextPlan, err := world.engine.PlanUp(t.Context(), stack, UpOptions{})
			if err != nil {
				t.Fatal(err)
			}
			if len(nextPlan.Warnings) != 0 {
				t.Errorf("expected no warning, got %v", nextPlan.Warnings)
			}

			// When the stack is uninstalled and the services still run, as those of somebody
			// else, then the status says it
			if _, err := world.engine.Down(t.Context(), stack, DownOptions{}); err != nil {
				t.Fatal(err)
			}
			report, err = world.engine.GetStatus(t.Context(), stack, StatusOptions{})
			if err != nil {
				t.Fatal(err)
			}
			if len(report.Services) != 2 {
				t.Errorf("expected two services, got %+v", report.Services)
			}
			if !strings.Contains(report.Note, "services are running for installations that are not in the records: api, database") {
				t.Errorf("expected a note about the services, got %q", report.Note)
			}
		})
	}
}
