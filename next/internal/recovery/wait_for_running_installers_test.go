package recovery_test

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/event"
)

func TestWaitForRunningInstallers(t *testing.T) {
	tests := []struct {
		name string
		// endsAfter is when the installer of api ends; 0 is never.
		endsAfter         time.Duration
		installationNames []string
		timeout           time.Duration
		cancelAfter       time.Duration
		expectedWaited    bool
		expectedError     error
		expectedStepCount int
	}{
		{
			name:              "it ends",
			endsAfter:         26 * time.Second,
			timeout:           10 * time.Minute,
			expectedWaited:    true,
			expectedStepCount: 2,
		},
		{
			// RecoverRuns finds it then.
			name:              "it does not end before the timeout",
			timeout:           time.Minute,
			expectedWaited:    true,
			expectedStepCount: 2,
		},
		{
			name:           "no timeout",
			timeout:        0,
			expectedWaited: true,
		},
		{
			name:              "canceled",
			timeout:           10 * time.Minute,
			cancelAfter:       time.Minute,
			expectedWaited:    true,
			expectedError:     context.Canceled,
			expectedStepCount: 2,
		},
		{
			name:              "the command names another installation",
			installationNames: []string{"web"},
			timeout:           10 * time.Minute,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				stack := newTestStack(t)
				runObject := newRunObject("01OTHER")
				runObject.State = driver.StateRunning
				stack.fakeDriver.AddRunObject(runObject, driver.Exit{})
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				if tc.cancelAfter > 0 {
					time.AfterFunc(tc.cancelAfter, cancel)
				}
				if tc.endsAfter > 0 {
					time.AfterFunc(tc.endsAfter, func() {
						if _, err := stack.fakeDriver.Stop(context.Background(), runObject.RunReference); err != nil {
							t.Error(err)
						}
					})
				}

				hasWaited, err := stack.recoverer.WaitForRunningInstallers(ctx, tc.installationNames, tc.timeout)
				if !errors.Is(err, tc.expectedError) {
					t.Errorf("expected the error %v, got %v", tc.expectedError, err)
				}
				if hasWaited != tc.expectedWaited {
					t.Errorf("expected waited: %v, got %v", tc.expectedWaited, hasWaited)
				}
				stepEvents := stack.events.Events()
				if len(stepEvents) != tc.expectedStepCount {
					t.Fatalf("expected %d events, got %+v", tc.expectedStepCount, stepEvents)
				}
				if tc.expectedStepCount > 0 && (stepEvents[0].Action != event.ActionWait || stepEvents[0].Resource != "installers:shop") {
					t.Errorf("expected it to say that it waits, got %+v", stepEvents[0])
				}
			})
		})
	}
}
