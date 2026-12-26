package engine

import (
	"errors"
	"testing"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/manifest"
	"github.com/sntns/nemo/next/pkg/plan"
	"github.com/sntns/nemo/next/pkg/records/memory"
)

func TestApplyUpPlan(t *testing.T) {
	// Given a stack whose database failed, and the plan that repairs it
	world := newFakeWorld(t)
	backend := memory.New(nil)
	stack := Stack{
		Manifest:       decodeManifest(t, shopManifest),
		RecordsBackend: backend,
	}
	options := UpOptions{Policy: plan.PolicyOnChange, CheckStatuses: true}
	if _, err := world.engine.Up(t.Context(), stack, options); err != nil {
		t.Fatal(err)
	}
	world.statuses["database"] = "Failed"
	reviewedPlan, err := world.engine.PlanUp(t.Context(), stack, options)
	if err != nil {
		t.Fatal(err)
	}
	actionCount := len(world.listActions())

	// When the manifest changed since, then the plan is refused
	changedManifest := decodeManifest(t, shopManifest)
	changedManifest.Installations[1].Parameters["log-level"] = manifest.NewLiteralValue("debug")
	changedStack := Stack{
		Manifest:       changedManifest,
		RecordsBackend: backend,
	}
	_, err = world.engine.Apply(t.Context(), changedStack, reviewedPlan, ApplyOptions{})
	if !errors.Is(err, errdefs.ErrConflict) {
		t.Errorf("expected error %v, got %v", errdefs.ErrConflict, err)
	}
	checkActions(t, world.listActions()[actionCount:])

	// When only the status changed since, then the plan is applied: it has the statuses
	// that were reviewed, and no installer is asked for another
	world.statuses["database"] = "Ready"
	if _, err := world.engine.Apply(t.Context(), stack, reviewedPlan, ApplyOptions{}); err != nil {
		t.Fatal(err)
	}
	checkActions(t, world.listActions()[actionCount:], "upgrade database", "upgrade api")
}

const vendorBundleWithOptionalPurgeJSON = `{
  "definitions": {
    "text": {"type": "string"}
  },
  "parameters": {
    "purge": {
      "definition": "text",
      "destination": {"env": "PURGE"},
      "applyTo": ["uninstall"]
    }
  }
}`

func TestApplyDownPlanChangedParameter(t *testing.T) {
	// Given the plan that uninstalls vendor and purges nothing
	world := newFakeWorld(t)
	pushForeignBundle(t, world, "vendor", "1.0.0", decodeBundleDocument(t, vendorBundleWithOptionalPurgeJSON))
	world.driver.RegisterProgram("registry.example.com/shop/vendor:1.0.0-installer", succeedInstaller)
	backend := memory.New(nil)
	newStackWithPurge := func(purge string) Stack {
		return Stack{
			Manifest:       decodeManifest(t, manifestWithoutAPI+"  - {name: vendor, bundle: {version: 1.0.0}, parameters: {purge: "+purge+"}}\n"),
			RecordsBackend: backend,
		}
	}
	reviewedStack := newStackWithPurge("none")
	if _, err := world.engine.Up(t.Context(), reviewedStack, UpOptions{}); err != nil {
		t.Fatal(err)
	}
	downOptions := DownOptions{Installations: []string{"vendor"}}
	reviewedPlan, err := world.engine.PlanDown(t.Context(), reviewedStack, downOptions)
	if err != nil {
		t.Fatal(err)
	}
	actionCount := len(world.listActions())

	// When the parameter changed since, then the plan is refused
	_, err = world.engine.Apply(t.Context(), newStackWithPurge("all"), reviewedPlan, ApplyOptions{})
	if !errors.Is(err, errdefs.ErrConflict) {
		t.Errorf("expected error %v, got %v", errdefs.ErrConflict, err)
	}
	checkErrorContains(t, err, "the parameters of vendor changed")
	checkActions(t, world.listActions()[actionCount:])

	// When nothing changed since, then the plan is applied
	if _, err := world.engine.Apply(t.Context(), reviewedStack, reviewedPlan, ApplyOptions{}); err != nil {
		t.Fatal(err)
	}
	uninstallEnvironment := world.getLastEnvironment(t, "uninstall vendor")
	if uninstallEnvironment["PURGE"] != "none" {
		t.Errorf("expected PURGE=none, got %v", uninstallEnvironment)
	}
}
