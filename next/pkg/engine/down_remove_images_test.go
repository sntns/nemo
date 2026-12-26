package engine

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/sntns/nemo/next/pkg/plan"
	"github.com/sntns/nemo/next/pkg/plan/plantest"
	"github.com/sntns/nemo/next/pkg/records/memory"
)

// addServiceImages adds the images of the services to a bundle that is in the registry.
func addServiceImages(t *testing.T, world *fakeWorld, name, version string, images map[string]any) {
	t.Helper()
	var document map[string]any
	bundleJSON := world.bundles.bundles["docker://registry.example.com/shop/"+name+":"+version].JSON
	if err := json.Unmarshal(bundleJSON, &document); err != nil {
		t.Fatal(err)
	}
	document["images"] = images
	world.bundles.pushBundle(t, name, version, document)
}

// database and api both have the image proxy:1.
func TestDownRemoveImages(t *testing.T) {
	const databaseInstaller = "registry.example.com/shop/database:16.2.0-installer"
	const apiInstaller = "registry.example.com/shop/api:1.4.0-installer"

	// Given an installed stack
	world := newFakeWorld(t)
	addServiceImages(t, world, "database", "16.2.0", map[string]any{
		"postgres": map[string]any{"image": "postgres:16", "description": "the database"},
		"proxy":    map[string]any{"image": "proxy:1", "description": "its proxy"},
	})
	addServiceImages(t, world, "api", "1.4.0", map[string]any{
		"api":   map[string]any{"image": "api:1", "description": "the API"},
		"proxy": map[string]any{"image": "proxy:1", "description": "its proxy"},
	})
	shop := Stack{Manifest: decodeManifest(t, shopManifest), RecordsBackend: memory.New(nil)}
	if _, err := world.engine.Up(t.Context(), shop, UpOptions{}); err != nil {
		t.Fatal(err)
	}

	// When a down does not ask for it, then it plans no removal of an image or of a volume
	downPlan, err := world.engine.PlanDown(t.Context(), shop, DownOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, node := range downPlan.Nodes {
		if node.Kind == plan.KindImage || node.Kind == plan.KindVolume {
			t.Errorf("expected no image and no volume in the plan, got %s", node.ID)
		}
	}

	// When only api goes down, then proxy:1 stays: database runs from it
	downPlan, err = world.engine.PlanDown(t.Context(), shop, DownOptions{Installations: []string{"api"}, RemoveImages: true})
	if err != nil {
		t.Fatal(err)
	}
	expectedImages := []string{"api:1", apiInstaller}
	for _, image := range expectedImages {
		if _, isPlanned := downPlan.Node("image:" + image); !isPlanned {
			t.Errorf("down of api: expected %s in the plan, got %q", image, plantest.FormatNodes(downPlan))
		}
	}
	if _, err := world.engine.Apply(t.Context(), shop, downPlan, ApplyOptions{}); err != nil {
		t.Fatal(err)
	}
	if removedImages := world.target.RemovedImages(); !slices.Equal(removedImages, expectedImages) {
		t.Errorf("down of api: expected the images %q removed, got %q", expectedImages, removedImages)
	}

	// When the stack goes down, then the other images are removed. Those of api are asked for
	// again: the records still have it, uninstalled.
	downPlan, err = world.engine.PlanDown(t.Context(), shop, DownOptions{RemoveImages: true})
	if err != nil {
		t.Fatal(err)
	}
	expectedImages = []string{"api:1", "postgres:16", "proxy:1", apiInstaller, databaseInstaller}
	for _, image := range expectedImages {
		if _, isPlanned := downPlan.Node("image:" + image); !isPlanned {
			t.Errorf("down: expected %s in the plan, got %q", image, plantest.FormatNodes(downPlan))
		}
	}
	removedCountBefore := len(world.target.RemovedImages())
	if _, err := world.engine.Apply(t.Context(), shop, downPlan, ApplyOptions{}); err != nil {
		t.Fatal(err)
	}
	if removedCount := len(world.target.RemovedImages()) - removedCountBefore; removedCount != len(expectedImages) {
		t.Errorf("down: expected %d images removed, got %d: %v", len(expectedImages), removedCount, world.target.Calls())
	}
}
