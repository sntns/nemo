package engine

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/sntns/nemo/next/pkg/bundle"
	"github.com/sntns/nemo/next/pkg/manifest"
	"github.com/sntns/nemo/next/pkg/records"
	"github.com/sntns/nemo/next/pkg/records/memory"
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
		Manifest:       decodeManifest(t, shopManifest),
		RecordsBackend: memory.New(nil),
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
