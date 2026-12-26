package engine

import (
	"context"
	"errors"
	"testing"

	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/records"
)

// A ^C during the install of database, which api needs.
func TestUpCanceledDuringARun(t *testing.T) {
	// Given an installer that runs until it is stopped
	world := newFakeWorld(t)
	installerStarted := make(chan struct{})
	world.driver.RegisterProgram("registry.example.com/shop/database:16.2.0-installer", func(ctx context.Context, operation driver.Operation, _ event.Sink) driver.Exit {
		if operation.Action == "io.cnab.status" {
			return driver.Exit{}
		}
		close(installerStarted)
		<-ctx.Done()
		return driver.Exit{Code: 143, Message: "stopped"}
	})

	// When the up is canceled once it started
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go func() {
		<-installerStarted
		cancel()
	}()
	shop := Stack{Manifest: decodeManifest(t, shopManifest)}
	result, err := world.engine.Up(ctx, shop, UpOptions{})

	// Then both installations are canceled
	var applyError *ApplyError
	if !errors.As(err, &applyError) {
		t.Fatalf("expected an ApplyError, got %v", err)
	}
	statuses := map[string]event.Status{}
	for _, nodeResult := range result.Nodes {
		statuses[nodeResult.ID] = nodeResult.Status
	}
	if statuses["installation:database"] != event.Canceled {
		t.Errorf("expected database canceled, got %v", statuses)
	}
	if statuses["installation:api"] != event.Canceled {
		t.Errorf("expected api canceled, got %v", statuses)
	}

	// And the records say so
	stackRecords, _, err := world.engine.GetRecords(t.Context(), shop)
	if err != nil {
		t.Fatal(err)
	}
	database := stackRecords.Installations["database"]
	if lastRun := database.LastRun(); lastRun.Status != records.Canceled {
		t.Errorf("expected the run of database recorded canceled, got %+v", lastRun)
	}
	if database.Installed {
		t.Error("expected database not installed in the records")
	}
	if runObjectActions := world.listRunObjectActions(t); len(runObjectActions) != 0 {
		t.Errorf("expected no run object left, got %v", runObjectActions)
	}
}
