package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/driver/drivertest"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/plan"
	"github.com/sntns/nemo/next/pkg/plan/plantest"
	"github.com/sntns/nemo/next/pkg/plugin"
	"github.com/sntns/nemo/next/pkg/records/memory"
)

// An output that cannot be read fails its run, and the output of an earlier run stays in the
// records. It is older than what is installed: each plan warns about it, until a run writes
// the output again.
func TestUpAfterLostOutput(t *testing.T) {
	const installerImage = "registry.example.com/shop/keeper:1.0.0-installer"
	tests := []struct {
		name          string
		exit          driver.Exit
		expectedError string
	}{
		{
			name:          "run that succeeded",
			exit:          driver.Exit{LostOutputs: []string{"tfstate"}},
			expectedError: "keeper: upgrade failed: outputs lost: tfstate",
		},
		{
			name: "run that failed",
			exit: driver.Exit{
				Code:        3,
				Message:     "the installer exited with code 3",
				LostOutputs: []string{"tfstate"},
			},
			expectedError: "keeper: upgrade failed: the installer exited with code 3; outputs lost: tfstate",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// Given an install that wrote its state
			world := newKeeperWorld(t)
			stack := newKeeperStack(t, "1.0.0", memory.New(nil))
			if _, err := world.engine.Up(t.Context(), stack, UpOptions{}); err != nil {
				t.Fatal(err)
			}

			// When the state that an upgrade wrote is lost, then the upgrade fails
			world.driver.RegisterProgram(installerImage, func(context.Context, driver.Operation, event.Sink) driver.Exit {
				return tc.exit
			})
			_, err := world.engine.Up(t.Context(), stack, UpOptions{})
			if err == nil {
				t.Fatal("expected an error: an output is lost")
			}
			if !strings.Contains(err.Error(), tc.expectedError) {
				t.Fatalf("expected the error %q, got %v", tc.expectedError, err)
			}
			world.driver.RegisterProgram(installerImage, world.runInstaller)

			// And the plans warn about the state that they start from
			stackRecords, _, err := world.engine.GetRecords(t.Context(), stack)
			if err != nil {
				t.Fatal(err)
			}
			installRunID := stackRecords.Installations["keeper"].Runs[0].ID
			upgradeRunID := stackRecords.Installations["keeper"].Runs[1].ID

			upPlan, err := world.engine.PlanUp(t.Context(), stack, UpOptions{Policy: plan.PolicyOnChange})
			if err != nil {
				t.Fatal(err)
			}
			expectedNodes := []string{"installation:keeper upgrade last upgrade failed"}
			if got := plantest.FormatNodes(upPlan); !slices.Equal(got, expectedNodes) {
				t.Errorf("expected the plan %q, got %q", expectedNodes, got)
			}
			expectedWarning := fmt.Sprintf("keeper: could not read the last value of output tfstate (run %s), so the upgrade uses an older value (run %s)", upgradeRunID, installRunID)
			if got := listDiagnosticTexts(upPlan); !slices.Contains(got, expectedWarning) {
				t.Errorf("expected the up to warn %q, got %q", expectedWarning, got)
			}

			downPlan, err := world.engine.PlanDown(t.Context(), stack, DownOptions{})
			if err != nil {
				t.Fatal(err)
			}
			expectedWarning = fmt.Sprintf("keeper: could not read the last value of output tfstate (run %s), so the uninstall uses an older value (run %s)", upgradeRunID, installRunID)
			if got := listDiagnosticTexts(downPlan); !slices.Contains(got, expectedWarning) {
				t.Errorf("expected the down to warn %q, got %q", expectedWarning, got)
			}

			// When the next upgrade writes its state, then it started from that of the install
			if _, err := world.engine.Up(t.Context(), stack, UpOptions{}); err != nil {
				t.Fatal(err)
			}
			if lastRun := world.startStates[len(world.startStates)-1]; lastRun != "upgrade from serial-1" {
				t.Errorf("expected an upgrade from serial-1, got %q", lastRun)
			}

			// And no plan warns any more
			upPlan, err = world.engine.PlanUp(t.Context(), stack, UpOptions{})
			if err != nil {
				t.Fatal(err)
			}
			if len(upPlan.Warnings) > 0 {
				t.Errorf("expected no warning, got %v", upPlan.Warnings)
			}
		})
	}
}

// disconnectedDriver is a driver whose connection to the target breaks once.
type disconnectedDriver struct {
	*drivertest.FakeDriver
	// nextWaitError is the error of the next Wait. The ones after it work.
	nextWaitError error
}

func (d *disconnectedDriver) Open(plugin.Config) (driver.Driver, error) {
	return d, nil
}

func (d *disconnectedDriver) Wait(ctx context.Context, runReference driver.RunReference, outputPaths map[string]string) (driver.Exit, error) {
	exit, err := d.FakeDriver.Wait(ctx, runReference, outputPaths)
	if d.nextWaitError != nil {
		waitError := d.nextWaitError
		d.nextWaitError = nil
		return driver.Exit{}, waitError
	}
	return exit, err
}

// The run object of a killed run is removed once its end is recorded, and not before.
func TestUpKeepsARunObjectThatItCannotRead(t *testing.T) {
	// Given an upgrade whose nemo was killed
	world := newKeeperWorld(t)
	brokenDriver := &disconnectedDriver{FakeDriver: world.driver}
	world.engine.plugins.Drivers = driver.Factories{"docker": brokenDriver.Open}
	stack := newKeeperStack(t, "1.0.0", memory.New(nil))
	if _, err := world.engine.Up(t.Context(), stack, UpOptions{}); err != nil {
		t.Fatal(err)
	}
	world.addKilledRun("01KILLED", "upgrade")

	// When the up cannot read how it ended, then it stops
	brokenDriver.nextWaitError = errors.New("connection reset by peer")
	_, err := world.engine.Up(t.Context(), stack, UpOptions{})
	if err == nil {
		t.Fatal("expected an error: the end of a run cannot be read")
	}
	if !strings.Contains(err.Error(), "connection reset by peer") {
		t.Errorf("expected the error of the connection, got %v", err)
	}

	// And the next up reads it
	if _, err := world.engine.Up(t.Context(), stack, UpOptions{}); err != nil {
		t.Fatal(err)
	}
	if len(world.staleRuns) > 0 {
		t.Errorf("expected the up to start from the last state, got %v", world.staleRuns)
	}
}

// The connection breaks while the installer runs: the up fails, and the next one reads the
// outputs of that run.
func TestUpAfterConnectionLostDuringARun(t *testing.T) {
	// Given an installed stack
	world := newKeeperWorld(t)
	brokenDriver := &disconnectedDriver{FakeDriver: world.driver}
	world.engine.plugins.Drivers = driver.Factories{"docker": brokenDriver.Open}
	stack := newKeeperStack(t, "1.0.0", memory.New(nil))
	if _, err := world.engine.Up(t.Context(), stack, UpOptions{}); err != nil {
		t.Fatal(err)
	}

	// When the connection breaks during an upgrade, then its run object stays
	brokenDriver.nextWaitError = errors.New("waiting for the container: connection reset by peer")
	if _, err := world.engine.Up(t.Context(), stack, UpOptions{}); err == nil {
		t.Fatal("expected an error: the connection broke")
	}
	if runObjectActions := world.listRunObjectActions(t); !slices.Equal(runObjectActions, []string{"upgrade keeper"}) {
		t.Fatalf("expected the run object of the upgrade, got %v", runObjectActions)
	}

	// And the next up starts from the state of that upgrade
	result, err := world.engine.Up(t.Context(), stack, UpOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(world.staleRuns) > 0 {
		t.Errorf("expected the up to start from the last state, got %v with the notes %v", world.staleRuns, result.Plan.Notes)
	}
}

// corruptLogDriver is the driver of a target whose logs cannot be read to their end. A host
// that lost its power leaves NULs in the log files of Docker.
type corruptLogDriver struct {
	*drivertest.FakeDriver
}

func (d corruptLogDriver) Open(plugin.Config) (driver.Driver, error) {
	return d, nil
}

func (d corruptLogDriver) Logs(ctx context.Context, runReference driver.RunReference) (io.ReadCloser, error) {
	logs, err := d.FakeDriver.Logs(ctx, runReference)
	if err != nil {
		return nil, err
	}
	return corruptLog{ReadCloser: logs}, nil
}

// corruptLog has an error in place of its end.
type corruptLog struct {
	io.ReadCloser
}

func (l corruptLog) Read(buffer []byte) (int, error) {
	readCount, err := l.ReadCloser.Read(buffer)
	if err == io.EOF {
		return readCount, errors.New(`the daemon said: error grabbing logs: invalid character '\x00' looking for beginning of value`)
	}
	return readCount, err
}

// The next command needs the end and the outputs of the killed run, not its log.
func TestUpAfterKilledRunWithUnreadableLog(t *testing.T) {
	// Given an upgrade whose nemo was killed, and whose log is corrupt
	world := newKeeperWorld(t)
	stack := newKeeperStack(t, "1.0.0", memory.New(nil))
	if _, err := world.engine.Up(t.Context(), stack, UpOptions{}); err != nil {
		t.Fatal(err)
	}
	world.addKilledRun("01KILLED", "upgrade")
	world.engine.plugins.Drivers = driver.Factories{"docker": corruptLogDriver{FakeDriver: world.driver}.Open}

	// When the stack goes up
	if _, err := world.engine.Up(t.Context(), stack, UpOptions{}); err != nil {
		t.Fatal(err)
	}

	// Then it starts from the last state, and a warning says that the log was cut
	if len(world.staleRuns) > 0 {
		t.Errorf("expected the up to start from the last state, got %v", world.staleRuns)
	}
	hasWarning := slices.ContainsFunc(world.events.Events(), func(emittedEvent event.Event) bool {
		return emittedEvent.Kind == event.Warning &&
			emittedEvent.RunID == "01KILLED" &&
			strings.Contains(emittedEvent.Text, "log of the installer is incomplete: the daemon said: error grabbing logs")
	})
	if !hasWarning {
		t.Errorf("expected a warning about the log of 01KILLED, got %+v", world.events.Events())
	}
}
