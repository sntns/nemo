package engine

import (
	"context"
	"testing"

	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/records"
	"github.com/sntns/nemo/next/pkg/records/memory"
)

// The last operation is the last one that acted on the stack.
func TestLastOperation(t *testing.T) {
	// Given a stack that is installed
	world := newFakeWorld(t)
	stack := Stack{
		Manifest:       decodeManifest(t, shopManifest),
		RecordsBackend: memory.New(nil),
	}
	var operationDuringUp records.Operation
	world.driver.RegisterProgram("registry.example.com/shop/api:1.4.0-installer", func(context.Context, driver.Operation, event.Sink) driver.Exit {
		operationDuringUp = loadStackRecords(t, world, stack).LastOperation
		return driver.Exit{}
	})
	if _, err := world.engine.Up(t.Context(), stack, UpOptions{}); err != nil {
		t.Fatal(err)
	}

	// Then the records say that the up ran, during it and after it
	if operationDuringUp.Name != "up" {
		t.Errorf("during the up: expected operation up, got %+v", operationDuringUp)
	}
	if operationDuringUp.Status != records.Running {
		t.Errorf("during the up: expected status %s, got %+v", records.Running, operationDuringUp)
	}
	stackRecords := loadStackRecords(t, world, stack)
	if stackRecords.LastOperation.Name != "up" {
		t.Errorf("after the up: expected operation up, got %+v", stackRecords.LastOperation)
	}
	if stackRecords.LastOperation.Status != records.Succeeded {
		t.Errorf("after the up: expected status %s, got %+v", records.Succeeded, stackRecords.LastOperation)
	}
	expectedWriter := world.engine.user + ", nemo dev"
	if stackRecords.Writer != expectedWriter {
		t.Errorf("expected writer %q, got %q", expectedWriter, stackRecords.Writer)
	}
	upOperation := stackRecords.LastOperation

	// When a down is refused, then it is not the last operation
	if _, err := world.engine.Down(t.Context(), stack, DownOptions{Installations: []string{"cache"}}); err == nil {
		t.Fatal("expected an unknown installation refused, got no error")
	}
	operationAfterDown := loadStackRecords(t, world, stack).LastOperation
	if operationAfterDown != upOperation {
		t.Errorf("after the refused down: expected %+v, got %+v", upOperation, operationAfterDown)
	}

	// When the records are moved, then the move is not either
	movedStack := Stack{Name: "shop", RecordsBackend: memory.New(nil)}
	if err := world.engine.CopyRecords(t.Context(), stack, movedStack, CopyRecordsOptions{}); err != nil {
		t.Fatal(err)
	}
	operationAfterMove := loadStackRecords(t, world, movedStack).LastOperation
	if operationAfterMove != upOperation {
		t.Errorf("after the move: expected %+v, got %+v", upOperation, operationAfterMove)
	}
}
