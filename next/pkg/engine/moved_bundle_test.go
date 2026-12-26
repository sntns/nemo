package engine

import (
	"context"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/sntns/nemo/next/pkg/bundle"
	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/plan"
	"github.com/sntns/nemo/next/pkg/records/memory"
)

// mirroredRegistry has the bundle keeper under several hosts, with the same digest.
type mirroredRegistry struct {
	*fakeRegistry
	// installerImages are where each host says that the image of the installer is.
	installerImages map[string]string
}

func (r mirroredRegistry) Pull(ctx context.Context, address, digest string) (bundle.PulledBundle, error) {
	host, _, _ := strings.Cut(strings.TrimPrefix(address, "docker://"), "/")
	registryAddress := strings.Replace(address, host, "registry.example.com", 1)
	pulledBundle, err := r.fakeRegistry.Pull(ctx, registryAddress, digest)
	if err != nil {
		return bundle.PulledBundle{}, err
	}
	pulledBundle.Address = address
	pulledBundle.Images = map[string]string{
		"registry.example.com/shop/keeper:1.0.0-installer": r.installerImages[host],
	}
	return pulledBundle, nil
}

// The bundle of an installation moves to another registry, and its images to another
// place. Nothing runs again, but the uninstall needs the new addresses: they are recorded.
func TestUpOnChangeAfterBundleMoved(t *testing.T) {
	// Given a bundle that is installed from a first registry
	world := newFakeWorld(t)
	pushForeignBundle(t, world, "keeper", "1.0.0", decodeBundleDocument(t, `{
		"definitions": {
			"text": {"type": "string"}
		},
		"parameters": {
			"size": {
				"definition": "text",
				"destination": {"env": "SIZE"}
			}
		}
	}`))
	registry := mirroredRegistry{
		fakeRegistry: world.bundles,
		installerImages: map[string]string{
			"registry.example.com": "first/keeper",
		},
	}
	world.engine.bundleSource = registry
	succeed := func(context.Context, driver.Operation, event.Sink) driver.Exit {
		return driver.Exit{}
	}
	world.driver.RegisterProgram("first/keeper", succeed)
	shop := newKeeperStack(t, "1.0.0", memory.New(nil))
	onChange := UpOptions{Policy: plan.PolicyOnChange}
	_, err := world.engine.Up(t.Context(), shop, onChange)
	if err != nil {
		t.Fatal(err)
	}

	shop.Manifest.Remote = strings.Replace(shop.Manifest.Remote, "registry.example.com", "mirror.example.com", 1)
	moves := []struct {
		name          string
		formerImage   string
		expectedImage string
	}{
		{
			name:          "bundle and installer moved",
			formerImage:   "first/keeper",
			expectedImage: "second/keeper",
		},
		{
			name:          "installer moved",
			formerImage:   "second/keeper",
			expectedImage: "third/keeper",
		},
	}
	for _, move := range moves {
		t.Run(move.name, func(t *testing.T) {
			// When it moves
			registry.installerImages["mirror.example.com"] = move.expectedImage
			world.driver.RegisterProgram(move.formerImage, nil)
			world.driver.RegisterProgram(move.expectedImage, succeed)

			// Then the plan has a note, and no change
			movedPlan, err := world.engine.PlanUp(t.Context(), shop, onChange)
			if err != nil {
				t.Fatal(err)
			}
			if len(movedPlan.Nodes) > 0 {
				t.Errorf("expected no change, got %s", movedPlan)
			}
			if len(movedPlan.Notes) != 1 {
				t.Fatalf("expected one note, got %v", movedPlan.Notes)
			}
			note := movedPlan.Notes[0]
			if note.Subject != "shop" {
				t.Errorf("expected a note about shop, got %s", note.Subject)
			}
			const expectedSummary = "keeper: the address of the bundle changed, but not its content"
			if !strings.HasPrefix(note.Summary, expectedSummary) {
				t.Errorf("expected the note %q, got %q", expectedSummary, note.Summary)
			}

			// And an up records the new addresses
			_, err = world.engine.Up(t.Context(), shop, onChange)
			if err != nil {
				t.Fatal(err)
			}
			recordedBundle := loadStackRecords(t, world, shop).Installations["keeper"].Bundle
			const expectedAddress = "docker://mirror.example.com/shop/keeper:1.0.0"
			if recordedBundle.Address != expectedAddress {
				t.Errorf("expected the address %s, got %s", expectedAddress, recordedBundle.Address)
			}
			recordedImages := slices.Collect(maps.Values(recordedBundle.Images))
			if !slices.Contains(recordedImages, move.expectedImage) {
				t.Errorf("expected the image %s, got %v", move.expectedImage, recordedImages)
			}
			nextPlan, err := world.engine.PlanUp(t.Context(), shop, onChange)
			if err != nil {
				t.Fatal(err)
			}
			if len(nextPlan.Nodes) > 0 {
				t.Errorf("expected no change in the next plan, got %s", nextPlan)
			}
			if len(nextPlan.Notes) > 0 {
				t.Errorf("expected no note in the next plan, got %v", nextPlan.Notes)
			}
		})
	}

	// And the uninstall runs from the last one
	_, err = world.engine.Down(t.Context(), shop, DownOptions{})
	if err != nil {
		t.Errorf("expected the down to succeed, got %v", err)
	}
	expectedActions := []string{"install keeper", "uninstall keeper"}
	if got := world.listActions(); !slices.Equal(got, expectedActions) {
		t.Errorf("expected %v, got %v", expectedActions, got)
	}
}
