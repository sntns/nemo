package drivertest

import (
	"context"
	"testing"
	"time"

	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/target"
)

// StopDuration is the time that the installer of SleepImage takes to stop.
const StopDuration = 200 * time.Millisecond

var (
	runTarget   = target.Identity{Kind: "swarm", ID: "k2x9"}
	otherTarget = target.Identity{Kind: "swarm", ID: "p7q1"}
)

// Harness gives the suite a driver, and the images to run on it.
type Harness struct {
	// Open opens a driver on a target that has no run object of the suite.
	Open func(t *testing.T) driver.Driver
	// OpenWithLostAnswers opens a driver whose target does everything that it
	// is asked, but loses two answers: that of the last request of Start, and
	// the next one. It is nil if the driver does not reach its target through a
	// network.
	OpenWithLostAnswers func(t *testing.T) driver.Driver
	// SucceedImage prints installing, writes postgres://db in the output url, and
	// exits with code 0.
	SucceedImage string
	// FailImage writes half in the output partial, and exits with another code.
	FailImage string
	// SleepImage prints waiting, and runs until it is stopped. Then it waits for
	// StopDuration, writes half in the output partial, prints stopped, and exits.
	SleepImage string
	// MissingImage is in no registry.
	MissingImage string
}

// TestDriver checks that a driver does what the interface driver.Driver says.
func TestDriver(t *testing.T, harness Harness) {
	t.Run("start and remove", func(t *testing.T) { testStartAndRemove(t, harness) })
	t.Run("start with lost answers", func(t *testing.T) { testStartWithLostAnswers(t, harness) })
	t.Run("start two runs that modify", func(t *testing.T) { testStartTwoRunsThatModify(t, harness) })
	t.Run("start after a previous run", func(t *testing.T) { testStartAfterPreviousRun(t, harness) })
	t.Run("start beside a run that modifies nothing", func(t *testing.T) { testStartBesideRunThatModifiesNothing(t, harness) })
	t.Run("installer that never started", func(t *testing.T) { testNeverStarted(t, harness) })
	t.Run("read back a run", func(t *testing.T) { testReadBackRun(t, harness) })
	t.Run("wait for a failed run", func(t *testing.T) { testWaitForFailedRun(t, harness) })
	t.Run("wait for some outputs", func(t *testing.T) { testWaitForSomeOutputs(t, harness) })
	t.Run("stop", func(t *testing.T) { testStop(t, harness) })
	t.Run("cancel a stop and the logs", func(t *testing.T) { testCancelStopAndLogs(t, harness) })
	t.Run("remove a running run", func(t *testing.T) { testRemoveRunningRun(t, harness) })
}

func newOperation(image, runID string, modifies bool) driver.Operation {
	return driver.Operation{
		RunReference: driver.RunReference{
			Stack:        "shop",
			Installation: "database",
			RunID:        runID,
			Target:       runTarget,
		},
		Action:   "install",
		Modifies: modifies,
		Image:    image,
		Bundle:   []byte(`{"schemaVersion":"1.2.0","name":"database","version":"1.0.0","invocationImages":[{"imageType":"docker","image":"` + image + `:1.0.0"}]}`),
		Outputs: map[string]string{
			"url":     "/cnab/app/outputs/url",
			"partial": "/cnab/app/outputs/partial",
		},
	}
}

// startRun starts a run, and removes it at the end of the test.
func startRun(t *testing.T, testedDriver driver.Driver, operation driver.Operation) {
	t.Helper()
	t.Cleanup(func() {
		if err := testedDriver.Remove(context.Background(), operation.RunReference); err != nil {
			t.Error(err)
		}
	})
	if err := testedDriver.Start(t.Context(), operation); err != nil {
		t.Fatal(err)
	}
}

// findOnlyRunObject returns the run object of a run, which must be the only one
// of its stack.
func findOnlyRunObject(t *testing.T, testedDriver driver.Driver, runReference driver.RunReference) driver.RunObject {
	t.Helper()
	runObjects, err := testedDriver.List(t.Context(), runReference.Stack, runReference.Target)
	if err != nil {
		t.Fatal(err)
	}
	if len(runObjects) != 1 || runObjects[0].RunReference != runReference {
		t.Fatalf("expected only the run %s in the list, got %+v", runReference.RunID, runObjects)
	}
	return runObjects[0]
}
