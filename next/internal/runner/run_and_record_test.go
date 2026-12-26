package runner_test

import (
	"context"
	"testing"
	"time"

	"github.com/sntns/nemo/next/internal/bus"
	"github.com/sntns/nemo/next/internal/runner"
	"github.com/sntns/nemo/next/internal/store"
	"github.com/sntns/nemo/next/pkg/driver/drivertest"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/records"
)

// The installer may still run: the run stays pending, and the error says what is known.
func TestRunAndRecordUnknownResult(t *testing.T) {
	const expectedText = "could not read how the install ended, and the installer may still be running. The next command will read the result: "
	tests := []struct {
		name          string
		driver        failingDriver
		image         string
		cancel        bool
		expectedError string
	}{
		{
			name:          "the installer did not start, and may be on the target",
			driver:        failingDriver{removeError: errConnectionReset},
			image:         drivertest.MissingImage,
			expectedError: expectedText + "image fake/missing: not found\nconnection reset by peer",
		},
		{
			name:          "the exit cannot be read",
			driver:        failingDriver{waitError: errConnectionReset},
			image:         drivertest.SucceedImage,
			expectedError: expectedText + "connection reset by peer",
		},
		{
			name:          "the installer cannot be stopped",
			driver:        failingDriver{stopError: errConnectionReset},
			image:         drivertest.SleepImage,
			cancel:        true,
			expectedError: expectedText + "connection reset by peer",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tc.driver.FakeDriver = drivertest.NewFakeDriver()
			testRunner := runner.Runner{
				Driver: tc.driver,
				Events: bus.New(event.Discard, "shop", "up", time.Now),
			}
			recorder := store.NewDryRunRecorder(nil, 10, time.Now)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if tc.cancel {
				time.AfterFunc(20*time.Millisecond, cancel)
			}

			pendingRun := records.PendingRun{ID: "01", Action: records.ActionInstall}
			_, _, err := testRunner.RunAndRecord(ctx, recorder, newOperation(tc.image), pendingRun, nil, false)

			if err == nil || err.Error() != tc.expectedError {
				t.Errorf("expected the error %q, got %v", tc.expectedError, err)
			}
			if recorder.StackRecords().Installations["database"].PendingRun == nil {
				t.Error("expected the run still pending in the records")
			}
		})
	}
}
