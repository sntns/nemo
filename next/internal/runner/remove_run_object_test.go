package runner_test

import (
	"context"
	"testing"
	"time"

	"github.com/sntns/nemo/next/internal/bus"
	"github.com/sntns/nemo/next/internal/runner"
	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/driver/drivertest"
	"github.com/sntns/nemo/next/pkg/event"
)

// remoteDriver is a driver across a network: a call whose context is canceled fails.
type remoteDriver struct {
	*drivertest.FakeDriver
}

func (d remoteDriver) Remove(ctx context.Context, runReference driver.RunReference) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return d.FakeDriver.Remove(ctx, runReference)
}

func TestRemoveRunObjectWhenCanceled(t *testing.T) {
	fakeDriver := drivertest.NewFakeDriver()
	testRunner := runner.Runner{
		Driver: remoteDriver{fakeDriver},
		Events: bus.New(event.Discard, "shop", "up", time.Now),
	}
	if _, err := testRunner.Run(t.Context(), newOperation(drivertest.SucceedImage), false, nil); err != nil {
		t.Fatal(err)
	}
	canceledCtx, cancel := context.WithCancel(t.Context())
	cancel()
	testRunner.RemoveRunObject(canceledCtx, testRunReference)

	runObjects, err := fakeDriver.List(t.Context(), "shop", testRunReference.Target)
	if err != nil {
		t.Fatal(err)
	}
	if len(runObjects) > 0 {
		t.Errorf("expected no run object left, got %v", runObjects)
	}
}
