package engine

import (
	"errors"
	"strings"
	"testing"

	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/records/memory"
	"github.com/sntns/nemo/next/pkg/target"
)

// Apply plans again, and does what the reviewed plan shows or nothing. Each case changes
// something after the review.
func TestApplyRefusesAChangeSinceTheReview(t *testing.T) {
	t.Run("network changed on the target", func(t *testing.T) {
		// The network would be recreated, and every container detached from it.
		world := newFakeWorld(t)
		shop, reviewedPlan := installAndPlan(t, world, memory.New(nil))
		runCountBefore := len(world.driver.Operations())
		callCountBefore := len(world.target.Calls())
		world.target.AddNetwork("shop", target.Network{
			Name:   "shop_default",
			Driver: "bridge",
			Hash:   "sha256:changed",
		})

		_, err := world.engine.Apply(t.Context(), shop, reviewedPlan, ApplyOptions{})
		if !errors.Is(err, errdefs.ErrConflict) {
			t.Errorf("expected ErrConflict, got %v", err)
		}
		if actions := world.listActions()[runCountBefore:]; len(actions) != 0 {
			t.Errorf("expected no run, got %v", actions)
		}
		if calls := world.target.Calls()[callCountBefore:]; len(calls) != 0 {
			t.Errorf("expected no change of the target, got %v", calls)
		}
	})

	t.Run("installation removed from the manifest", func(t *testing.T) {
		// api would be uninstalled.
		world := newFakeWorld(t)
		backend := memory.New(nil)
		_, reviewedPlan := installAndPlan(t, world, backend)
		runCountBefore := len(world.driver.Operations())

		stackWithoutAPI := Stack{Manifest: decodeManifest(t, manifestWithoutAPI), RecordsBackend: backend}
		_, err := world.engine.Apply(t.Context(), stackWithoutAPI, reviewedPlan, ApplyOptions{})
		if !errors.Is(err, errdefs.ErrConflict) {
			t.Errorf("expected ErrConflict, got %v", err)
		}
		if actions := world.listActions()[runCountBefore:]; len(actions) != 0 {
			t.Errorf("expected no run, got %v", actions)
		}
	})

	t.Run("installation recorded by another command", func(t *testing.T) {
		// The manifest does not have api: it would be uninstalled.
		world := newFakeWorld(t)
		backend := memory.New(nil)
		stackWithoutAPI := Stack{Manifest: decodeManifest(t, manifestWithoutAPI), RecordsBackend: backend}
		if _, err := world.engine.Up(t.Context(), stackWithoutAPI, UpOptions{}); err != nil {
			t.Fatal(err)
		}
		reviewedPlan, err := world.engine.PlanUp(t.Context(), stackWithoutAPI, UpOptions{})
		if err != nil {
			t.Fatal(err)
		}
		shop := Stack{Manifest: decodeManifest(t, shopManifest), RecordsBackend: backend}
		if _, err := world.engine.Up(t.Context(), shop, UpOptions{}); err != nil {
			t.Fatal(err)
		}
		runCountBefore := len(world.driver.Operations())

		_, err = world.engine.Apply(t.Context(), stackWithoutAPI, reviewedPlan, ApplyOptions{})
		if !errors.Is(err, errdefs.ErrConflict) {
			t.Errorf("expected ErrConflict, got %v", err)
		}
		if actions := world.listActions()[runCountBefore:]; len(actions) != 0 {
			t.Errorf("expected no run, got %v", actions)
		}
	})
}

// The recreation of a network was reviewed, and not that it cuts off billing, which was
// attached to it since.
func TestApplyRefusesToRecreateANetworkAttachedSinceTheReview(t *testing.T) {
	// Given a reviewed plan that recreates the network
	world := newFakeWorld(t)
	shop := Stack{Manifest: decodeManifest(t, shopManifest), RecordsBackend: memory.New(nil)}
	if _, err := world.engine.Up(t.Context(), shop, UpOptions{}); err != nil {
		t.Fatal(err)
	}
	world.target.AddNetwork("shop", target.Network{
		Name:   "shop_default",
		Driver: "bridge",
		Hash:   "sha256:changed",
	})
	reviewedPlan, err := world.engine.PlanUp(t.Context(), shop, UpOptions{})
	if err != nil {
		t.Fatal(err)
	}

	// When billing is attached to it, then the plan is refused before anything runs
	world.target.AttachToNetwork("shop_default", target.Attachment{Service: "billing"})
	runCountBefore := len(world.driver.Operations())
	_, err = world.engine.Apply(t.Context(), shop, reviewedPlan, ApplyOptions{})
	if err == nil {
		t.Fatal("expected an error: billing is on the network")
	}
	if !strings.Contains(err.Error(), "billing") {
		t.Errorf("expected the error to name billing, got %v", err)
	}
	if actions := world.listActions()[runCountBefore:]; len(actions) != 0 {
		t.Errorf("expected no run, got %v", actions)
	}

	// When billing is detached, then the plan is applied
	world.target.AttachToNetwork("shop_default")
	if _, err := world.engine.Apply(t.Context(), shop, reviewedPlan, ApplyOptions{}); err != nil {
		t.Errorf("expected the reviewed plan to be applied, got %v", err)
	}
}

// The plan and the apply both read the end of a killed run: the plan in memory, the apply
// under the lock. Both must find the same thing, or every plan would be refused.
func TestApplyReviewedPlanAfterKill(t *testing.T) {
	t.Run("pending run of the records", func(t *testing.T) {
		world := newFakeWorld(t)
		shop := Stack{Manifest: decodeManifest(t, shopManifest)}
		if _, err := world.engine.Up(t.Context(), shop, UpOptions{}); err != nil {
			t.Fatal(err)
		}
		backend, _, err := world.engine.openRecords(shop)
		if err != nil {
			t.Fatal(err)
		}
		recordKilledRun(t, world, backend, "api", "1.4.0", "01KILLED", "upgrade")
		addRunObject(world, "api", "01KILLED", "upgrade", driver.StateExited, driver.Exit{})

		reviewedPlan, err := world.engine.PlanUp(t.Context(), shop, UpOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := world.engine.Apply(t.Context(), shop, reviewedPlan, ApplyOptions{}); err != nil {
			t.Errorf("expected the reviewed plan to be applied, got %v", err)
		}
	})

	// Terraform saves the records once the apply succeeded: the plan and the apply have the
	// same ones, without the run.
	t.Run("run that the records do not have", func(t *testing.T) {
		world := newFakeWorld(t)
		backend := memory.New(nil)
		shop := Stack{Manifest: decodeManifest(t, shopManifest), RecordsBackend: backend}
		if _, err := world.engine.Up(t.Context(), shop, UpOptions{}); err != nil {
			t.Fatal(err)
		}
		addRunObject(world, "api", "01OTHER", "upgrade", driver.StateExited, driver.Exit{})
		savedRecords := backend.Document()

		plannedStack := Stack{Manifest: decodeManifest(t, shopManifest), RecordsBackend: memory.New(savedRecords)}
		reviewedPlan, err := world.engine.PlanUp(t.Context(), plannedStack, UpOptions{})
		if err != nil {
			t.Fatal(err)
		}
		appliedStack := Stack{Manifest: decodeManifest(t, shopManifest), RecordsBackend: memory.New(savedRecords)}
		if _, err := world.engine.Apply(t.Context(), appliedStack, reviewedPlan, ApplyOptions{}); err != nil {
			t.Errorf("expected the reviewed plan to be applied, got %v", err)
		}
	})

	t.Run("run without any records", func(t *testing.T) {
		world := newFakeWorld(t)
		addRunObject(world, "api", "01OTHER", "upgrade", driver.StateExited, driver.Exit{})

		plannedStack := Stack{Manifest: decodeManifest(t, shopManifest), RecordsBackend: memory.New(nil)}
		reviewedPlan, err := world.engine.PlanUp(t.Context(), plannedStack, UpOptions{})
		if err != nil {
			t.Fatal(err)
		}
		appliedStack := Stack{Manifest: decodeManifest(t, shopManifest), RecordsBackend: memory.New(nil)}
		if _, err := world.engine.Apply(t.Context(), appliedStack, reviewedPlan, ApplyOptions{}); err != nil {
			t.Errorf("expected the reviewed plan to be applied, got %v", err)
		}
	})
}
