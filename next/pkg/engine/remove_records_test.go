package engine

import (
	"errors"
	"strings"
	"testing"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/records"
	"github.com/sntns/nemo/next/pkg/records/memory"
)

// The installer of a first install may have left something on the target.
func TestRemoveRecordsOfPendingInstall(t *testing.T) {
	world := newFakeWorld(t)
	shop := Stack{
		Manifest:       decodeManifest(t, shopManifest),
		RecordsBackend: memory.New(nil),
	}
	_, err := world.engine.Up(t.Context(), shop, UpOptions{})
	if err != nil {
		t.Fatal(err)
	}
	changeStackRecords(t, world, shop, func(stackRecords *records.StackRecords) {
		stackRecords.Installations = map[string]*records.Installation{
			"database": {
				PendingRun: &records.PendingRun{
					ID:     "1",
					Action: "install",
					Target: testTargetID,
				},
			},
		}
	})

	err = world.engine.RemoveRecords(t.Context(), shop, RemoveRecordsOptions{})
	if !errors.Is(err, errdefs.ErrPrecondition) {
		t.Fatalf("expected ErrPrecondition, got %v", err)
	}
	const expectedError = "stack shop is still installed: database on swarm k2x9"
	if !strings.Contains(err.Error(), expectedError) {
		t.Errorf("expected the error %q, got %v", expectedError, err)
	}

	err = world.engine.RemoveRecords(t.Context(), shop, RemoveRecordsOptions{Force: true})
	if err != nil {
		t.Errorf("expected the records removed by force, got %v", err)
	}
}
