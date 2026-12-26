package drivertest

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/target"
)

// The outputs come back, and the run object stays until it is removed.
func testStartAndRemove(t *testing.T, harness Harness) {
	testedDriver := harness.Open(t)
	operation := newOperation(harness.SucceedImage, "01", true)

	startRun(t, testedDriver, operation)
	exit, err := testedDriver.Wait(t.Context(), operation.RunReference, operation.Outputs)
	if err != nil {
		t.Fatal(err)
	}
	if exit.Code != 0 {
		t.Fatalf("expected the exit code 0, got %+v", exit)
	}
	if string(exit.Outputs["url"]) != "postgres://db" {
		t.Fatalf("expected the output url, got %q", exit.Outputs)
	}
	if len(exit.LostOutputs) > 0 {
		t.Fatalf("expected no lost output, because the installer never wrote partial, got %q", exit.LostOutputs)
	}

	// A cluster reports the end of a Job a moment after the end of its pod.
	runObject := findOnlyRunObject(t, testedDriver, operation.RunReference)
	deadline := time.Now().Add(5 * time.Second)
	for runObject.State != driver.StateExited && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
		runObject = findOnlyRunObject(t, testedDriver, operation.RunReference)
	}
	if runObject.State != driver.StateExited {
		t.Fatalf("expected an exited run object after the end of the installer, got %+v", runObject)
	}
	if time.Since(runObject.EndedAt).Abs() > time.Minute {
		t.Fatalf("expected the installer to have ended less than a minute ago, got %s", runObject.EndedAt)
	}

	for range 2 {
		if err := testedDriver.Remove(t.Context(), operation.RunReference); err != nil {
			t.Fatalf("expected Remove to succeed, the second time too, got %v", err)
		}
	}
	if _, err := testedDriver.Wait(t.Context(), operation.RunReference, operation.Outputs); !errors.Is(err, errdefs.ErrNotFound) {
		t.Fatalf("expected Wait to return ErrNotFound for a removed run, got %v", err)
	}
	if _, err := testedDriver.Logs(t.Context(), operation.RunReference); !errors.Is(err, errdefs.ErrNotFound) {
		t.Fatalf("expected Logs to return ErrNotFound for a removed run, got %v", err)
	}
	stopped, err := testedDriver.Stop(t.Context(), operation.RunReference)
	if err != nil {
		t.Fatalf("expected Stop to succeed for a removed run, got %v", err)
	}
	if stopped {
		t.Fatal("expected Stop to return false for a removed run")
	}
	runObjects, err := testedDriver.List(t.Context(), operation.Stack, operation.Target)
	if err != nil {
		t.Fatal(err)
	}
	if len(runObjects) != 0 {
		t.Fatalf("expected no run object, got %+v", runObjects)
	}
}

// If the answer of the target is lost, the installer may have started. Start
// must not return an error then.
func testStartWithLostAnswers(t *testing.T, harness Harness) {
	if harness.OpenWithLostAnswers == nil {
		t.Skip("this driver does not reach its target through a network")
	}
	testedDriver := harness.OpenWithLostAnswers(t)
	operation := newOperation(harness.SleepImage, "12", true)

	startRun(t, testedDriver, operation)

	runObject := findOnlyRunObject(t, testedDriver, operation.RunReference)
	if runObject.State != driver.StateRunning {
		t.Fatalf("expected a running run object, got %+v", runObject)
	}
}

// Two runs that modify the same installation never run at the same time.
func testStartTwoRunsThatModify(t *testing.T, harness Harness) {
	testedDriver := harness.Open(t)
	firstOperation := newOperation(harness.SleepImage, "03", true)
	secondOperation := newOperation(harness.SucceedImage, "04", true)

	startRun(t, testedDriver, firstOperation)

	runObject := findOnlyRunObject(t, testedDriver, firstOperation.RunReference)
	if runObject.State != driver.StateRunning {
		t.Fatalf("expected a running run object, got %+v", runObject)
	}
	if !runObject.Modifies || runObject.Action != "install" {
		t.Fatalf("expected the action of the operation, and that it modifies, got %+v", runObject)
	}
	if runObject.Name == "" || runObject.StopCommand == "" {
		t.Fatalf("expected a name and a command to stop the installer, got %+v", runObject)
	}

	runObjects, err := testedDriver.List(t.Context(), "other", runTarget)
	if err != nil {
		t.Fatal(err)
	}
	if len(runObjects) != 0 {
		t.Fatalf("expected no run object in another stack, got %+v", runObjects)
	}
	runObjects, err = testedDriver.List(t.Context(), "shop", otherTarget)
	if err != nil {
		t.Fatal(err)
	}
	if len(runObjects) != 0 {
		t.Fatalf("expected no run object on another target, got %+v", runObjects)
	}
	runObjects, err = testedDriver.List(t.Context(), "shop", target.Identity{})
	if err != nil {
		t.Fatal(err)
	}
	if len(runObjects) != 0 {
		t.Fatalf("expected no run object without a target, got %+v", runObjects)
	}

	if err := testedDriver.Start(t.Context(), secondOperation); !errors.Is(err, errdefs.ErrAlreadyExists) {
		t.Fatalf("expected ErrAlreadyExists for a second run, got %v", err)
	}
	if err := testedDriver.Remove(t.Context(), secondOperation.RunReference); err != nil {
		t.Fatal(err)
	}
	runObject = findOnlyRunObject(t, testedDriver, firstOperation.RunReference)
	if runObject.State != driver.StateRunning {
		t.Fatalf("expected the first run to be running after the removal of the second, got %+v", runObject)
	}
}

// A run can start when the previous one has ended and is not removed yet. A
// second run after the same previous one cannot.
func testStartAfterPreviousRun(t *testing.T, harness Harness) {
	testedDriver := harness.Open(t)
	previousOperation := newOperation(harness.SucceedImage, "15", true)
	nextOperation := newOperation(harness.SleepImage, "16", true)
	nextOperation.PreviousRunID = previousOperation.RunID
	otherOperation := newOperation(harness.SucceedImage, "17", true)
	otherOperation.PreviousRunID = previousOperation.RunID

	startRun(t, testedDriver, previousOperation)
	if _, err := testedDriver.Wait(t.Context(), previousOperation.RunReference, previousOperation.Outputs); err != nil {
		t.Fatal(err)
	}
	startRun(t, testedDriver, nextOperation)
	if err := testedDriver.Start(t.Context(), otherOperation); !errors.Is(err, errdefs.ErrAlreadyExists) {
		t.Fatalf("expected ErrAlreadyExists for a second run after %s, got %v", previousOperation.RunID, err)
	}

	exit, err := testedDriver.Wait(t.Context(), previousOperation.RunReference, previousOperation.Outputs)
	if err != nil {
		t.Fatal(err)
	}
	if string(exit.Outputs["url"]) != "postgres://db" {
		t.Fatalf("expected the output url of the previous run, got %+v", exit)
	}
	if err := testedDriver.Remove(t.Context(), previousOperation.RunReference); err != nil {
		t.Fatal(err)
	}
	runObject := findOnlyRunObject(t, testedDriver, nextOperation.RunReference)
	if runObject.State != driver.StateRunning {
		t.Fatalf("expected the next run to be running after the removal of the previous one, got %+v", runObject)
	}
	if runObject.PreviousRunID != previousOperation.RunID {
		t.Fatalf("expected the previous run %s, got %+v", previousOperation.RunID, runObject)
	}
}

// A run that modifies nothing, such as a status, does not block another run.
func testStartBesideRunThatModifiesNothing(t *testing.T, harness Harness) {
	testedDriver := harness.Open(t)
	statusOperation := newOperation(harness.SleepImage, "06", false)
	statusOperation.Action = "io.cnab.status"
	installOperation := newOperation(harness.SucceedImage, "07", true)

	startRun(t, testedDriver, statusOperation)
	runObject := findOnlyRunObject(t, testedDriver, statusOperation.RunReference)
	if runObject.Modifies {
		t.Fatalf("expected a run object that modifies nothing, got %+v", runObject)
	}

	startRun(t, testedDriver, installOperation)
	exit, err := testedDriver.Wait(t.Context(), installOperation.RunReference, installOperation.Outputs)
	if err != nil {
		t.Fatal(err)
	}
	if exit.Code != 0 {
		t.Fatalf("expected the install to succeed while a status runs, got %+v", exit)
	}
}

// When the installer cannot start, either Start returns an error, or Wait returns an
// exit whose NeverStarted is true. In both cases, Remove leaves nothing on the target.
func testNeverStarted(t *testing.T, harness Harness) {
	canceledContext, cancel := context.WithCancel(t.Context())
	cancel()
	testCases := []struct {
		name  string
		ctx   context.Context
		image string
	}{
		{
			name:  "missing image",
			ctx:   t.Context(),
			image: harness.MissingImage,
		},
		{
			name:  "context canceled before the start",
			ctx:   canceledContext,
			image: harness.SucceedImage,
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			testedDriver := harness.Open(t)
			operation := newOperation(testCase.image, "09", true)

			startError := testedDriver.Start(testCase.ctx, operation)
			if startError == nil {
				exit, err := testedDriver.Wait(t.Context(), operation.RunReference, operation.Outputs)
				if err != nil {
					t.Fatal(err)
				}
				if !exit.NeverStarted || exit.Code == 0 {
					t.Fatalf("expected an exit that says that the installer never started, got %+v", exit)
				}
				if len(exit.LostOutputs) > 0 {
					t.Fatalf("expected no lost output, because the installer never started, got %q", exit.LostOutputs)
				}
			}

			if err := testedDriver.Remove(t.Context(), operation.RunReference); err != nil {
				t.Fatalf("expected Remove to succeed after a failed start, got %v", err)
			}
			runObjects, err := testedDriver.List(t.Context(), operation.Stack, operation.Target)
			if err != nil {
				t.Fatal(err)
			}
			if len(runObjects) != 0 {
				t.Fatalf("expected no run object, got %+v", runObjects)
			}
		})
	}
}
