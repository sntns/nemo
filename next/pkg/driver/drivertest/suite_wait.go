package drivertest

import (
	"io"
	"strconv"
	"strings"
	"testing"
)

// A later command can read a run that has ended, several times.
func testReadBackRun(t *testing.T, harness Harness) {
	testedDriver := harness.Open(t)
	operation := newOperation(harness.SucceedImage, "05", true)
	startRun(t, testedDriver, operation)
	if _, err := testedDriver.Wait(t.Context(), operation.RunReference, operation.Outputs); err != nil {
		t.Fatal(err)
	}

	runObject := findOnlyRunObject(t, testedDriver, operation.RunReference)
	exit, err := testedDriver.Wait(t.Context(), runObject.RunReference, operation.Outputs)
	if err != nil {
		t.Fatal(err)
	}
	if exit.Code != 0 || string(exit.Outputs["url"]) != "postgres://db" {
		t.Fatalf("expected the same exit when it is read again, got %+v", exit)
	}

	stopped, err := testedDriver.Stop(t.Context(), operation.RunReference)
	if err != nil {
		t.Fatal(err)
	}
	if stopped {
		t.Fatal("expected Stop to return false for a run that has ended")
	}

	for range 2 {
		logs, err := testedDriver.Logs(t.Context(), operation.RunReference)
		if err != nil {
			t.Fatal(err)
		}
		printedText, err := io.ReadAll(logs)
		logs.Close()
		if err != nil {
			t.Fatal(err)
		}
		if strings.Count(string(printedText), "installing") != 1 {
			t.Fatalf("expected the line installing once, got %q", printedText)
		}
	}
}

// The failure of a bundle is an exit with its outputs, and not an error.
func testWaitForFailedRun(t *testing.T, harness Harness) {
	testedDriver := harness.Open(t)
	operation := newOperation(harness.FailImage, "02", true)

	startRun(t, testedDriver, operation)
	exit, err := testedDriver.Wait(t.Context(), operation.RunReference, operation.Outputs)
	if err != nil {
		t.Fatal(err)
	}

	if exit.Code == 0 || !strings.Contains(exit.Message, strconv.Itoa(exit.Code)) {
		t.Fatalf("expected a failure whose message has its code, got %+v", exit)
	}
	if string(exit.Outputs["partial"]) != "half" || len(exit.LostOutputs) > 0 {
		t.Fatalf("expected the output partial and no lost output, got %q and %q", exit.Outputs, exit.LostOutputs)
	}
}

// Wait only returns the outputs that the caller asks for.
func testWaitForSomeOutputs(t *testing.T, harness Harness) {
	testedDriver := harness.Open(t)
	operation := newOperation(harness.SucceedImage, "08", true)
	operation.Outputs = map[string]string{"partial": "/cnab/app/outputs/partial"}

	startRun(t, testedDriver, operation)
	for range 2 {
		exit, err := testedDriver.Wait(t.Context(), operation.RunReference, operation.Outputs)
		if err != nil {
			t.Fatal(err)
		}
		if len(exit.Outputs) > 0 {
			t.Fatalf("expected no output, because the caller did not ask for url, got %q", exit.Outputs)
		}
	}
}
