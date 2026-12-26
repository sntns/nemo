package drivertest

import (
	"bufio"
	"context"
	"errors"
	"io"
	"testing"
	"time"

	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/errdefs"
)

// Only Stop stops a run. The end of the context of a Wait does not. The log and
// the outputs of a stopped installer can still be read.
func testStop(t *testing.T, harness Harness) {
	testedDriver := harness.Open(t)
	operation := newOperation(harness.SleepImage, "10", true)
	startRun(t, testedDriver, operation)

	// Given a Wait that was canceled
	shortContext, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if exit, err := testedDriver.Wait(shortContext, operation.RunReference, operation.Outputs); err == nil {
		t.Fatalf("expected Wait to return an error at the end of its context, got %+v", exit)
	}
	runObject := findOnlyRunObject(t, testedDriver, operation.RunReference)
	if runObject.State != driver.StateRunning {
		t.Fatalf("expected the installer to be running after a canceled Wait, got %+v", runObject)
	}

	// And a reader that has read the first line
	logs, err := testedDriver.Logs(t.Context(), operation.RunReference)
	if err != nil {
		t.Fatal(err)
	}
	defer logs.Close()
	lines := bufio.NewReader(logs)
	firstLine, err := lines.ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	if firstLine != "waiting\n" {
		t.Fatalf("expected the first line of the installer, got %q", firstLine)
	}

	// And a Wait and another reader that start before the Stop
	type waitResult struct {
		exit driver.Exit
		err  error
	}
	waitResults := make(chan waitResult, 1)
	go func() {
		exit, err := testedDriver.Wait(t.Context(), operation.RunReference, operation.Outputs)
		waitResults <- waitResult{exit: exit, err: err}
	}()
	type logsResult struct {
		printedText string
		err         error
	}
	logsResults := make(chan logsResult, 1)
	go func() {
		allLogs, err := testedDriver.Logs(t.Context(), operation.RunReference)
		if err != nil {
			logsResults <- logsResult{err: err}
			return
		}
		defer allLogs.Close()
		printedText, err := io.ReadAll(allLogs)
		logsResults <- logsResult{printedText: string(printedText), err: err}
	}()
	time.Sleep(50 * time.Millisecond)

	// When it is stopped
	stopped, err := testedDriver.Stop(t.Context(), operation.RunReference)
	if err != nil {
		t.Fatal(err)
	}
	if !stopped {
		t.Fatal("expected Stop to return true for a running installer")
	}

	// Then it has ended
	runObject = findOnlyRunObject(t, testedDriver, operation.RunReference)
	if runObject.State != driver.StateExited {
		t.Fatalf("expected an exited run object after Stop, got %+v", runObject)
	}

	// And its outputs and its last lines are read
	finishedWait := <-waitResults
	if finishedWait.err != nil {
		t.Fatal(finishedWait.err)
	}
	if string(finishedWait.exit.Outputs["partial"]) != "half" || len(finishedWait.exit.LostOutputs) > 0 {
		t.Fatalf("expected the output partial, got %+v", finishedWait.exit)
	}
	lastLines, err := io.ReadAll(lines)
	if err != nil {
		t.Fatal(err)
	}
	if string(lastLines) != "stopped\n" {
		t.Fatalf("expected the last line of the installer, got %q", lastLines)
	}
	finishedLogs := <-logsResults
	if finishedLogs.err != nil {
		t.Fatal(finishedLogs.err)
	}
	if finishedLogs.printedText != "waiting\nstopped\n" {
		t.Fatalf("expected all the lines of the installer, got %q", finishedLogs.printedText)
	}

	// And it prevents the next run until it is removed
	nextOperation := newOperation(harness.SleepImage, "11", true)
	if err := testedDriver.Start(t.Context(), nextOperation); !errors.Is(err, errdefs.ErrAlreadyExists) {
		t.Fatalf("expected ErrAlreadyExists until the run is removed, got %v", err)
	}
}

// The end of the context of a Logs or of a Stop does not stop the installer.
func testCancelStopAndLogs(t *testing.T, harness Harness) {
	testedDriver := harness.Open(t)
	operation := newOperation(harness.SleepImage, "18", true)
	startRun(t, testedDriver, operation)

	logsContext, cancelLogs := context.WithCancel(t.Context())
	defer cancelLogs()
	logs, err := testedDriver.Logs(logsContext, operation.RunReference)
	if err != nil {
		t.Fatal(err)
	}
	defer logs.Close()
	lines := bufio.NewReader(logs)
	if _, err := lines.ReadString('\n'); err != nil {
		t.Fatal(err)
	}
	readErrors := make(chan error, 1)
	go func() {
		_, err := io.Copy(io.Discard, lines)
		readErrors <- err
	}()
	cancelLogs()
	select {
	case err := <-readErrors:
		if err == nil {
			t.Fatal("expected an error from the logs whose context was canceled")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("expected the logs to end within 5 s after their context was canceled")
	}

	stopContext, cancelStop := context.WithTimeout(t.Context(), StopDuration/4)
	defer cancelStop()
	_, err = testedDriver.Stop(stopContext, operation.RunReference)
	if err == nil {
		t.Fatal("expected an error from the Stop whose context ended")
	}
	if errors.Is(err, driver.ErrStopTimeout) {
		t.Fatalf("expected another error than ErrStopTimeout: the context of the caller ended, got %v", err)
	}
}

// Remove returns once the installer has ended.
func testRemoveRunningRun(t *testing.T, harness Harness) {
	testedDriver := harness.Open(t)
	operation := newOperation(harness.SleepImage, "13", true)
	startRun(t, testedDriver, operation)
	logs, err := testedDriver.Logs(t.Context(), operation.RunReference)
	if err != nil {
		t.Fatal(err)
	}
	defer logs.Close()
	if _, err := bufio.NewReader(logs).ReadString('\n'); err != nil {
		t.Fatal(err)
	}

	removeStart := time.Now()
	if err := testedDriver.Remove(t.Context(), operation.RunReference); err != nil {
		t.Fatal(err)
	}
	if removeDuration := time.Since(removeStart); removeDuration < StopDuration {
		t.Fatalf("expected Remove to return after the end of the installer, got a return after %s", removeDuration)
	}

	nextOperation := newOperation(harness.SleepImage, "14", true)
	startRun(t, testedDriver, nextOperation)
}
