package runner_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sntns/nemo/next/internal/bus"
	"github.com/sntns/nemo/next/internal/runner"
	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/driver/drivertest"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/records"
	"github.com/sntns/nemo/next/pkg/target"
)

const neverStartedImage = "test/never-started"

var (
	errConnectionReset = errors.New("connection reset by peer")

	testRunReference = driver.RunReference{
		Stack:        "shop",
		Installation: "database",
		RunID:        "01",
		Target:       target.Identity{Kind: "swarm", ID: "k2x9"},
	}
)

// failingDriver is a fake driver whose calls return these errors, if they are given.
type failingDriver struct {
	*drivertest.FakeDriver
	startError  error
	logsError   error
	waitError   error
	stopError   error
	removeError error
	// removeDuringWait removes the run object while the installer runs, as a person
	// does.
	removeDuringWait bool
}

func (d failingDriver) Start(ctx context.Context, operation driver.Operation) error {
	if d.startError != nil {
		return d.startError
	}
	return d.FakeDriver.Start(ctx, operation)
}

func (d failingDriver) Logs(ctx context.Context, runReference driver.RunReference) (io.ReadCloser, error) {
	if d.logsError != nil {
		return nil, d.logsError
	}
	return d.FakeDriver.Logs(ctx, runReference)
}

func (d failingDriver) Wait(ctx context.Context, runReference driver.RunReference, outputPaths map[string]string) (driver.Exit, error) {
	if d.removeDuringWait {
		if err := d.FakeDriver.Remove(ctx, runReference); err != nil {
			return driver.Exit{}, err
		}
	}
	if d.waitError != nil {
		return driver.Exit{}, d.waitError
	}
	return d.FakeDriver.Wait(ctx, runReference, outputPaths)
}

func (d failingDriver) Stop(ctx context.Context, runReference driver.RunReference) (bool, error) {
	if d.stopError != nil {
		return true, d.stopError
	}
	return d.FakeDriver.Stop(ctx, runReference)
}

func (d failingDriver) Remove(ctx context.Context, runReference driver.RunReference) error {
	if d.removeError != nil {
		return d.removeError
	}
	return d.FakeDriver.Remove(ctx, runReference)
}

// newOperation returns the install of a database that has one output, url.
func newOperation(image string) driver.Operation {
	return driver.Operation{
		RunReference: testRunReference,
		Action:       records.ActionInstall,
		Modifies:     true,
		Image:        image,
		Outputs:      map[string]string{"url": "/cnab/app/outputs/url"},
	}
}

func TestRun(t *testing.T) {
	_, networkTimeoutError := net.DialTimeout("tcp", "127.0.0.1:1", time.Nanosecond)
	tests := []struct {
		name   string
		driver failingDriver
		image  string
		// cancel cancels the command while the installer runs.
		cancel bool

		expectedNotStarted   bool // the target never had the installer
		expectedError        string
		expectedStatus       records.RunStatus
		expectedNeverStarted bool
		expectedMessage      string // its first words
		expectedLostOutputs  []string
		expectedWarning      string
	}{
		{
			name:                 "missing image",
			image:                drivertest.MissingImage,
			expectedNotStarted:   true,
			expectedStatus:       records.Failed,
			expectedNeverStarted: true,
			expectedMessage:      "the installer could not start: ",
		},
		{
			// The installer may run as long as its run object is there.
			name:               "missing image, and the run object cannot be removed",
			driver:             failingDriver{removeError: errConnectionReset},
			image:              drivertest.MissingImage,
			expectedNotStarted: true,
			expectedError:      "connection reset",
		},
		{
			name:                 "the target never starts it",
			image:                neverStartedImage,
			expectedStatus:       records.Failed,
			expectedNeverStarted: true,
			expectedMessage:      "the installer could not start: the cluster cannot pull it",
		},
		{
			name:            "the logs cannot be read",
			driver:          failingDriver{logsError: errConnectionReset},
			image:           drivertest.SucceedImage,
			expectedStatus:  records.Succeeded,
			expectedWarning: "log of the installer is incomplete: connection reset",
		},
		{
			name:          "the exit cannot be read",
			driver:        failingDriver{waitError: errConnectionReset},
			image:         drivertest.SucceedImage,
			expectedError: "connection reset",
		},
		{
			name:            "canceled",
			image:           drivertest.SleepImage,
			cancel:          true,
			expectedStatus:  records.Canceled,
			expectedMessage: "stopped: the installer exited with code 143",
		},
		{
			name:          "canceled, and the installer cannot be stopped",
			driver:        failingDriver{stopError: errConnectionReset},
			image:         drivertest.SleepImage,
			cancel:        true,
			expectedError: "connection reset",
		},
		{
			// A timeout of the network is not ErrStopTimeout.
			name:          "canceled, and the network times out",
			driver:        failingDriver{stopError: networkTimeoutError},
			image:         drivertest.SleepImage,
			cancel:        true,
			expectedError: "i/o timeout",
		},
		{
			name:                "canceled, and the installer does not end in time",
			driver:              failingDriver{stopError: driver.ErrStopTimeout},
			image:               drivertest.SleepImage,
			cancel:              true,
			expectedStatus:      records.Canceled,
			expectedMessage:     "stopped: the installer did not end in time, and may still be running",
			expectedLostOutputs: []string{"url"},
		},
		{
			name:                "the run object is removed while the installer runs",
			driver:              failingDriver{removeDuringWait: true},
			image:               drivertest.SleepImage,
			expectedStatus:      records.Failed,
			expectedMessage:     "the installer was removed from the target while it was running",
			expectedLostOutputs: []string{"url"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tc.driver.FakeDriver = drivertest.NewFakeDriver()
			tc.driver.RegisterProgram(neverStartedImage, func(context.Context, driver.Operation, event.Sink) driver.Exit {
				return driver.Exit{Code: -1, Message: "the cluster cannot pull it", NeverStarted: true}
			})
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if tc.cancel {
				time.AfterFunc(20*time.Millisecond, cancel)
			}
			var events event.Recorder
			testRunner := runner.Runner{
				Driver: tc.driver,
				Events: bus.New(&events, "shop", "up", time.Now),
			}
			hasStarted := false
			result, err := testRunner.Run(ctx, newOperation(tc.image), false, func() { hasStarted = true })

			if hasStarted == tc.expectedNotStarted {
				t.Errorf("expected the installer started: %v, got %v", !tc.expectedNotStarted, hasStarted)
			}
			if tc.expectedError != "" {
				if err == nil || !strings.Contains(err.Error(), tc.expectedError) {
					t.Fatalf("expected the error %q, got %v and %+v", tc.expectedError, err, result)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if result.Status != tc.expectedStatus || result.NeverStarted != tc.expectedNeverStarted {
				t.Errorf("expected %s, never started: %v, got %+v", tc.expectedStatus, tc.expectedNeverStarted, result)
			}
			if !strings.HasPrefix(result.Message, tc.expectedMessage) {
				t.Errorf("expected the message %q, got %q", tc.expectedMessage, result.Message)
			}
			if !slices.Equal(result.LostOutputs, tc.expectedLostOutputs) {
				t.Errorf("expected the lost outputs %v, got %v", tc.expectedLostOutputs, result.LostOutputs)
			}
			hasWarning := slices.ContainsFunc(events.Events(), func(emittedEvent event.Event) bool {
				return emittedEvent.Kind == event.Warning && strings.Contains(emittedEvent.Text, tc.expectedWarning)
			})
			if tc.expectedWarning != "" && !hasWarning {
				t.Errorf("expected the warning %q, got %+v", tc.expectedWarning, events.Events())
			}
		})
	}
}

// An installer that passes its deadline is stopped, and its run is failed. Its
// outputs are read. What it printed while it was stopped is not the reason.
func TestRunWithADeadline(t *testing.T) {
	fakeDriver := drivertest.NewFakeDriver()
	fakeDriver.RegisterProgram("slow", func(ctx context.Context, _ driver.Operation, events event.Sink) driver.Exit {
		<-ctx.Done()
		events.Emit(event.Event{Text: `{"kind":"error","error":"context canceled"}`})
		return driver.Exit{
			Code:    143,
			Outputs: map[string][]byte{"url": []byte("half")},
		}
	})
	testRunner := runner.Runner{
		Driver:          fakeDriver,
		Events:          bus.New(event.Discard, "shop", "up", time.Now),
		DeadlineSetting: "installer.deadline",
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	slowOperation := newOperation("slow")
	slowOperation.Deadline = 20 * time.Millisecond
	result, err := testRunner.Run(ctx, slowOperation, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != records.Failed || result.Reason != "" {
		t.Errorf("expected it failed without a reason, got %+v", result)
	}
	if expected := "the installer was stopped because it ran for more than 20ms (installer.deadline): the installer exited with code 143"; result.Message != expected {
		t.Errorf("expected the message %q, got %q", expected, result.Message)
	}
	if string(result.Outputs["url"]) != "half" {
		t.Errorf("expected the output that it wrote, got %v", result.Outputs)
	}

	fastOperation := newOperation(drivertest.SucceedImage)
	fastOperation.RunID = "02"
	fastOperation.PreviousRunID = "01"
	fastOperation.Deadline = time.Minute
	result, err = testRunner.Run(t.Context(), fastOperation, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != records.Succeeded {
		t.Errorf("expected the installer that ends before its deadline succeeded, got %+v", result)
	}
}

// A result is recorded and shown: it has no secret of the run, whatever the
// installer, the target or a registry says.
func TestRunMasksSecrets(t *testing.T) {
	const secret = "hunter2-hunter2"
	secretError := errors.New("refused " + secret)
	tests := []struct {
		name   string
		driver failingDriver
	}{
		{
			name: "in the exit and in the logs",
		},
		{
			name:   "in the error of the wait",
			driver: failingDriver{waitError: secretError},
		},
		{
			name:   "in the error of the start",
			driver: failingDriver{startError: secretError},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tc.driver.FakeDriver = drivertest.NewFakeDriver()
			tc.driver.RegisterProgram("refused", func(_ context.Context, _ driver.Operation, events event.Sink) driver.Exit {
				events.Emit(event.Event{Text: `{"kind":"service","id":"shop_db","status":"failed","text":"refused ` + secret + `"}`})
				return driver.Exit{Code: 1, Message: "exited after " + secret}
			})
			eventBus := bus.New(event.Discard, "shop", "up", time.Now)
			eventBus.RegisterRun("01", "installation:database", [][]byte{[]byte(secret)})
			testRunner := runner.Runner{Driver: tc.driver, Events: eventBus}
			result, err := testRunner.Run(t.Context(), newOperation("refused"), true, nil)

			texts := fmt.Sprintf("%s | %s | %v", result.Message, result.Reason, err)
			if strings.Contains(texts, secret) || !strings.Contains(texts, "***") {
				t.Errorf("expected the secret masked, got %q", texts)
			}
		})
	}
}

func TestRunCanceledBeforeTheStart(t *testing.T) {
	testRunner := runner.Runner{
		Driver: drivertest.NewFakeDriver(),
		Events: bus.New(event.Discard, "shop", "up", time.Now),
	}
	canceledCtx, cancel := context.WithCancel(t.Context())
	cancel()
	result, err := testRunner.Run(canceledCtx, newOperation(drivertest.SucceedImage), false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != records.Canceled || !result.NeverStarted {
		t.Errorf("expected it canceled and never started, got %+v", result)
	}
}
