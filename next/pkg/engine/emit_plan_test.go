package engine

import (
	"maps"
	"testing"

	"github.com/sntns/nemo/next/internal/load"
	"github.com/sntns/nemo/next/pkg/event"
)

// A front end shows how many services of an installation are ready, out of all of them.
func TestPlanEventsHaveServiceCount(t *testing.T) {
	world := newFakeWorld(t)
	databaseServices := []string{"database"}
	world.engine.renderer = resourceRenderer{func(installationName string, _ load.Bundle) load.BundleResources {
		if installationName == "database" {
			return load.BundleResources{ServiceNames: databaseServices}
		}
		return load.BundleResources{ServiceNames: []string{installationName}}
	}}
	stack := Stack{Manifest: decodeManifest(t, shopManifest)}
	if _, err := world.engine.Up(t.Context(), stack, UpOptions{}); err != nil {
		t.Fatal(err)
	}
	// The next up counts the services of the new bundle, not of the installed one.
	databaseServices = []string{"database", "migrate"}
	expectedCounts := map[string]int64{
		"installation:database": 2,
		"installation:api":      1,
	}

	upEvents := &event.Recorder{}
	if _, err := world.engine.Up(t.Context(), stack, UpOptions{Events: upEvents}); err != nil {
		t.Fatal(err)
	}
	if serviceCounts := listPlannedServiceCounts(upEvents); !maps.Equal(serviceCounts, expectedCounts) {
		t.Errorf("up: expected %v, got %v", expectedCounts, serviceCounts)
	}

	// Down has no bundle of the manifest: it counts the services of the installed ones.
	downEvents := &event.Recorder{}
	if _, err := world.engine.Down(t.Context(), stack, DownOptions{Events: downEvents}); err != nil {
		t.Fatal(err)
	}
	if serviceCounts := listPlannedServiceCounts(downEvents); !maps.Equal(serviceCounts, expectedCounts) {
		t.Errorf("down: expected %v, got %v", expectedCounts, serviceCounts)
	}
}

func listPlannedServiceCounts(events *event.Recorder) map[string]int64 {
	serviceCounts := map[string]int64{}
	for _, e := range events.Events() {
		if e.Kind == event.Plan && e.Total > 0 {
			serviceCounts[e.NodeID] = e.Total
		}
	}
	return serviceCounts
}
