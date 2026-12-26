package engine

import (
	"slices"
	"strings"
	"testing"

	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/manifest"
	"github.com/sntns/nemo/next/pkg/records/memory"
)

// Terraform saves the records after the command. If it is killed before, only the run objects
// have how the runs ended: each one stays until a next command gets records that have it.
func TestRunObjectsStayUntilTheRecordsAreSaved(t *testing.T) {
	world := newFakeWorld(t)
	shop := Stack{Manifest: decodeManifest(t, shopManifest), RecordsBackend: memory.New(nil)}

	if _, err := world.engine.Up(t.Context(), shop, UpOptions{}); err != nil {
		t.Fatal(err)
	}
	expected := []string{"install api", "install database"}
	if runObjectActions := world.listRunObjectActions(t); !slices.Equal(runObjectActions, expected) {
		t.Errorf("after the first up: expected the run objects %q, got %q", expected, runObjectActions)
	}

	if _, err := world.engine.PlanUp(t.Context(), shop, UpOptions{}); err != nil {
		t.Fatal(err)
	}
	if runObjectActions := world.listRunObjectActions(t); !slices.Equal(runObjectActions, expected) {
		t.Errorf("after a plan: expected the run objects %q, got %q", expected, runObjectActions)
	}

	if _, err := world.engine.Up(t.Context(), shop, UpOptions{}); err != nil {
		t.Fatal(err)
	}
	expected = []string{"upgrade api", "upgrade database"}
	if runObjectActions := world.listRunObjectActions(t); !slices.Equal(runObjectActions, expected) {
		t.Errorf("after the second up: expected the run objects %q, got %q", expected, runObjectActions)
	}

	if _, err := world.engine.Down(t.Context(), shop, DownOptions{Installations: []string{"api"}}); err != nil {
		t.Fatal(err)
	}
	expected = []string{"uninstall api"}
	if runObjectActions := world.listRunObjectActions(t); !slices.Equal(runObjectActions, expected) {
		t.Errorf("after the down of api: expected the run objects %q, got %q", expected, runObjectActions)
	}

	// No command comes after a down: it leaves none.
	if _, err := world.engine.Down(t.Context(), shop, DownOptions{}); err != nil {
		t.Fatal(err)
	}
	if runObjectActions := world.listRunObjectActions(t); len(runObjectActions) != 0 {
		t.Errorf("after the down: expected no run object, got %q", runObjectActions)
	}
}

// An up of database alone reads the end of the killed run of keeper, and runs nothing for it.
// Terraform is killed before it saves the records: the run object is still the only copy.
func TestUpOfAnotherInstallationKeepsTheRunObjectOfAKilledRun(t *testing.T) {
	// Given shop and keeper, installed, and an upgrade of keeper whose nemo was killed
	world := newKeeperWorld(t)
	shopWithKeeper := decodeManifest(t, shopManifest)
	shopWithKeeper.Installations = append(shopWithKeeper.Installations, manifest.Installation{
		Name:   "keeper",
		Bundle: manifest.BundleRef{Version: "1.0.0"},
	})
	backend := memory.New(nil)
	if _, err := world.engine.Up(t.Context(), Stack{Manifest: shopWithKeeper, RecordsBackend: backend}, UpOptions{}); err != nil {
		t.Fatal(err)
	}
	savedRecords := backend.Document()
	world.addKilledRun("01KILLED", "upgrade")

	// When database goes up alone, and its records are lost
	databaseOnly := UpOptions{Installations: []string{"database"}}
	if _, err := world.engine.Up(t.Context(), Stack{Manifest: shopWithKeeper, RecordsBackend: memory.New(savedRecords)}, databaseOnly); err != nil {
		t.Fatal(err)
	}

	// Then the next up of keeper starts from the state of its killed upgrade
	if _, err := world.engine.Up(t.Context(), Stack{Manifest: shopWithKeeper, RecordsBackend: memory.New(savedRecords)}, UpOptions{}); err != nil {
		t.Fatal(err)
	}
	if len(world.staleRuns) > 0 {
		t.Errorf("expected keeper to start from its last state, got %v", world.staleRuns)
	}
}

// Docker does not remove the image of a container that exists: the run objects go first.
func TestDownRemovesTheRunObjectsBeforeTheImages(t *testing.T) {
	world := newFakeWorld(t)
	shop := Stack{Manifest: decodeManifest(t, shopManifest), RecordsBackend: memory.New(nil)}
	if _, err := world.engine.Up(t.Context(), shop, UpOptions{}); err != nil {
		t.Fatal(err)
	}

	var leftAtImageRemoval []string
	world.engine.events = event.SinkFunc(func(emittedEvent event.Event) {
		if strings.HasPrefix(emittedEvent.NodeID, "image:") && emittedEvent.Status == event.Done {
			leftAtImageRemoval = append(leftAtImageRemoval, world.listRunObjectActions(t)...)
		}
	})
	if _, err := world.engine.Down(t.Context(), shop, DownOptions{RemoveImages: true}); err != nil {
		t.Fatal(err)
	}

	if len(world.target.RemovedImages()) == 0 {
		t.Error("expected images removed, got none")
	}
	if len(leftAtImageRemoval) > 0 {
		t.Errorf("expected no run object once an image is removed, got %v", leftAtImageRemoval)
	}
}
