package runner_test

import (
	"testing"

	"github.com/sntns/nemo/next/internal/runner"
)

func TestAcquireSlot(t *testing.T) {
	testRunner := runner.Runner{Slots: make(chan struct{}, 1)}
	releaseSlot, err := testRunner.AcquireSlot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(testRunner.Slots) != 1 {
		t.Errorf("expected the slot taken, got %d taken", len(testRunner.Slots))
	}
	releaseSlot()
	if len(testRunner.Slots) != 0 {
		t.Errorf("expected the slot released, got %d taken", len(testRunner.Slots))
	}
}
