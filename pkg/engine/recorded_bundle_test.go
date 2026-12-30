package engine

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/sntns/nemo/pkg/bundle"
	"github.com/sntns/nemo/pkg/errdefs"
	"github.com/sntns/nemo/pkg/manifest"
	"github.com/sntns/nemo/pkg/plan"
	"github.com/sntns/nemo/pkg/records"
	"github.com/sntns/nemo/pkg/records/memory"
)

// unauthorizedSource is a registry that refuses every pull.
type unauthorizedSource struct {
	bundle.Source
}

func (unauthorizedSource) Pull(context.Context, string, string) (bundle.PulledBundle, error) {
	return bundle.PulledBundle{}, errors.New("unauthorized: log in to registry.example.com")
}

// The registry of what is installed may be out of reach: a status and an uninstall take
// the bundle of the records.
func TestStatusAndDownWithoutRegistry(t *testing.T) {
	world := newFakeWorld(t)
	shop := Stack{
		Manifest: decodeManifest(t, shopManifest),
		Records:  memory.New(nil),
	}
	_, err := world.engine.Up(t.Context(), shop, UpOptions{})
	if err != nil {
		t.Fatal(err)
	}
	world.engine.bundleSource = unauthorizedSource{}

	// The records have the bundles.
	const expectedStatus = "Ready: shop_database 1/1 running"
	if got := world.getStatusAnswer(t, shop, "database", manifest.CallerInputs{}); got != expectedStatus {
		t.Errorf("expected the status %q, got %q", expectedStatus, got)
	}
	_, err = world.engine.Down(t.Context(), shop, DownOptions{Installations: []string{"api"}})
	if err != nil {
		t.Errorf("expected the uninstall of api to succeed, got %v", err)
	}
	if got := world.listActions(); !slices.Contains(got, "uninstall api") {
		t.Errorf("expected uninstall api, got %v", got)
	}

	// The records lost them.
	changeStackRecords(t, world, shop, func(stackRecords *records.StackRecords) {
		stackRecords.Bundles = nil
	})
	const expectedError = "do not contain the bundle.json with the digest"
	if got := world.getStatusAnswer(t, shop, "database", manifest.CallerInputs{}); !strings.Contains(got, expectedError) {
		t.Errorf("expected the error %q instead of a status, got %q", expectedError, got)
	}
	_, err = world.engine.Down(t.Context(), shop, DownOptions{})
	if err == nil || !strings.Contains(err.Error(), expectedError) {
		t.Errorf("expected the error %q, got %v", expectedError, err)
	}
	if got := world.listActions(); slices.Contains(got, "uninstall database") {
		t.Errorf("expected database not uninstalled, got %v", got)
	}
}

// stoppedRegistry does not answer.
type stoppedRegistry struct {
	bundle.Source
}

func (stoppedRegistry) Pull(context.Context, string, string) (bundle.PulledBundle, error) {
	return bundle.PulledBundle{}, errdefs.Errorf(errdefs.ErrUnavailable, "the registry does not answer")
}

// The registry is down: a stack that does not change has an empty plan, another parameter
// is applied with the recorded bundle, and another version is refused.
func TestUpWithoutRegistry(t *testing.T) {
	world := newFakeWorld(t)
	shop := Stack{
		Manifest: decodeManifest(t, shopManifest),
		Records:  memory.New(nil),
	}
	onChange := UpOptions{Policy: plan.PolicyOnChange}
	if _, err := world.engine.Up(t.Context(), shop, onChange); err != nil {
		t.Fatal(err)
	}
	actionCount := len(world.listActions())
	world.engine.bundleSource = stoppedRegistry{}

	unchangedPlan, err := world.engine.PlanUp(t.Context(), shop, onChange)
	if err != nil {
		t.Fatal(err)
	}
	if len(unchangedPlan.Nodes) > 0 {
		t.Errorf("expected nothing to do, got %v", unchangedPlan.Nodes)
	}
	if len(unchangedPlan.Warnings) != 1 {
		t.Errorf("expected one warning for both bundles, got %v", unchangedPlan.Warnings)
	}
	checkErrorContains(t, unchangedPlan.Warnings, "shop: the registry does not answer: the bundles of the records are used for database, api")
	if len(unchangedPlan.Notes) > 0 {
		t.Errorf("expected no note, because the records do not change, got %v", unchangedPlan.Notes)
	}

	shop.Manifest.Installations[1].Parameters["log-level"] = manifest.NewLiteralValue("debug")
	changedPlan, err := world.engine.PlanUp(t.Context(), shop, onChange)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := world.engine.Apply(t.Context(), shop, changedPlan, ApplyOptions{}); err != nil {
		t.Fatal(err)
	}
	checkActions(t, world.listActions()[actionCount:], "upgrade api")

	shop.Manifest.Installations[1].Bundle.Version = "9.9.9"
	if _, err := world.engine.PlanUp(t.Context(), shop, onChange); !errors.Is(err, errdefs.ErrUnavailable) {
		t.Errorf("expected the error of the registry for a new version, got %v", err)
	}
}
