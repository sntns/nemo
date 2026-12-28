package apply_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/sntns/nemo/next/internal/load"
	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/driver/drivertest"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/orchestrator"
	"github.com/sntns/nemo/next/pkg/plan"
	"github.com/sntns/nemo/next/pkg/records"
	"github.com/sntns/nemo/next/pkg/target"
)

// A node that this nemo does not know, or cannot do, fails: it is never taken for
// another one, nor ignored.
func TestApplyUnsupportedNode(t *testing.T) {
	tests := []struct {
		name string
		node plan.Node
	}{
		{
			name: "unknown kind",
			node: plan.Node{ID: "cron:nightly", Kind: "cron", Name: "nightly", Action: plan.ActionCreate},
		},
		{
			name: "unknown action",
			node: plan.Node{ID: "network:shop", Kind: plan.KindNetwork, Name: "shop", Action: "rename"},
		},
		{
			name: "action of another kind on a network",
			node: plan.Node{ID: "network:shop", Kind: plan.KindNetwork, Name: "shop", Action: plan.ActionUpgrade},
		},
		{
			name: "action of another kind on a volume",
			node: plan.Node{ID: "volume:shop", Kind: plan.KindVolume, Name: "shop", Action: plan.ActionRecreate},
		},
		{
			name: "action of another kind on an image",
			node: plan.Node{ID: "image:proxy:1", Kind: plan.KindImage, Name: "proxy:1", Action: plan.ActionCreate},
		},
		{
			name: "action of another kind on an installation",
			node: newAPINode(plan.ActionCreate),
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			stack := newTestStack(t)
			result, err := stack.applier.Apply(t.Context(), newUpPlan(tc.node), newBundlesWithNetwork(t), load.InstalledBundles{})
			if err != nil {
				t.Fatal(err)
			}
			if result.Nodes[0].Status != event.Failed || !errors.Is(result.Nodes[0].Err, errdefs.ErrNotImplemented) {
				t.Errorf("expected ErrNotImplemented, got %+v", result.Nodes[0])
			}
			if len(stack.fakeDriver.Operations()) > 0 || len(stack.fakeTarget.Calls()) > 0 {
				t.Errorf("expected nothing done, got %v and %v", stack.fakeDriver.Operations(), stack.fakeTarget.Calls())
			}
		})
	}
}

// An installation is removed from the records if nothing ever installed it and if
// nothing asks for it any more. Any other is the only trace of what is on a target.
func TestApplyForgetsInstallationsNeverInstalled(t *testing.T) {
	failedInstall := records.Run{Action: records.ActionInstall, Status: records.Failed}
	succeededInstall := records.Run{Action: records.ActionInstall, Status: records.Succeeded, Target: testTargetID}
	succeededUninstall := records.Run{Action: records.ActionUninstall, Status: records.Succeeded, Target: testTargetID}
	tests := []struct {
		name            string
		installation    records.Installation
		direction       plan.Direction
		names           []string
		isInManifest    bool
		expectedRemoved bool
	}{
		{
			name:            "removed from the manifest",
			installation:    records.Installation{Runs: []records.Run{failedInstall}},
			direction:       plan.DirectionUp,
			expectedRemoved: true,
		},
		{
			name:         "in the manifest",
			installation: records.Installation{Runs: []records.Run{failedInstall}},
			direction:    plan.DirectionUp,
			isInManifest: true,
		},
		{
			name:         "installed",
			installation: records.Installation{Runs: []records.Run{failedInstall}, LastAppliedRun: succeededInstall},
			direction:    plan.DirectionUp,
		},
		{
			name:         "uninstalled",
			installation: records.Installation{Runs: []records.Run{succeededUninstall}, LastAppliedRun: succeededUninstall},
			direction:    plan.DirectionUp,
		},
		{
			name:         "pending run",
			installation: records.Installation{PendingRun: &records.PendingRun{Action: records.ActionInstall}},
			direction:    plan.DirectionUp,
		},
		{
			name:            "named by a down",
			installation:    records.Installation{Runs: []records.Run{failedInstall}},
			direction:       plan.DirectionDown,
			names:           []string{"api"},
			expectedRemoved: true,
		},
		{
			name:         "not named by a down",
			installation: records.Installation{Runs: []records.Run{failedInstall}},
			direction:    plan.DirectionDown,
			names:        []string{"web"},
		},
		{
			// An up that names installations uninstalls nothing.
			name:         "named by an up",
			installation: records.Installation{Runs: []records.Run{failedInstall}},
			direction:    plan.DirectionUp,
			names:        []string{"api"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			stack := newTestStack(t)
			stack.recordInstallation(t, tc.installation)
			manifestBundles := load.ManifestBundles{}
			if tc.isInManifest {
				manifestBundles.Bundles = map[string]load.RenderedBundle{"api": {}}
			}
			appliedPlan := &plan.Plan{
				Stack:   "shop",
				Request: plan.Request{Direction: tc.direction, Installations: tc.names},
			}

			_, err := stack.applier.Apply(t.Context(), appliedPlan, manifestBundles, load.InstalledBundles{})
			if err != nil {
				t.Fatal(err)
			}
			_, isRecorded := stack.applier.Recorder.StackRecords().Installations["api"]
			if isRecorded == tc.expectedRemoved {
				t.Errorf("expected it to be forgotten: %v, but it is recorded: %v", tc.expectedRemoved, isRecorded)
			}
		})
	}
}

// No installer runs before the records say so, and its run object stays until its
// end is recorded: it is the only trace of it.
func TestApplyWhenTheRecordsCannotBeWritten(t *testing.T) {
	tests := []struct {
		name string
		// firstFailedWrite is the first write that fails. Write 1 says that the command
		// runs, 2 that the installer will start, 3 that it started, 4 how it ended.
		firstFailedWrite int
		expectedRunCount int
	}{
		{
			name:             "before the installer starts",
			firstFailedWrite: 2,
			expectedRunCount: 0,
		},
		{
			name:             "after the installer ended",
			firstFailedWrite: 4,
			expectedRunCount: 1,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			stack := newTestStack(t)
			stack.recordsStore.mustFail = func(writeNumber int) bool { return writeNumber >= tc.firstFailedWrite }
			result, err := stack.applier.Apply(t.Context(), newUpPlan(newAPINode(plan.ActionInstall)), newBundlesWithNetwork(t), load.InstalledBundles{})
			if err == nil {
				t.Fatal("expected an error")
			}
			if result == nil || result.Nodes[0].Status != event.Failed {
				t.Fatalf("expected api failed, got %+v", result)
			}

			if got := len(stack.fakeDriver.Operations()); got != tc.expectedRunCount {
				t.Errorf("expected %d installers started, got %d", tc.expectedRunCount, got)
			}
			runObjects, err := stack.fakeDriver.List(t.Context(), "shop", testTargetID)
			if err != nil {
				t.Fatal(err)
			}
			if len(runObjects) != tc.expectedRunCount {
				t.Errorf("expected %d run objects left, got %v", tc.expectedRunCount, runObjects)
			}
		})
	}
}

// If nemo is killed now, the run is recorded as one that never started.
func TestApplyWarnsWhenTheInstallerStartIsNotRecorded(t *testing.T) {
	stack := newTestStack(t)
	stack.recordsStore.mustFail = func(writeNumber int) bool { return writeNumber == 3 }
	_, err := stack.applier.Apply(t.Context(), newUpPlan(newAPINode(plan.ActionInstall)), newBundlesWithNetwork(t), load.InstalledBundles{})
	if err != nil {
		t.Fatal(err)
	}
	if !stack.hasWarning("could not record that the installer started: connection reset by peer") {
		t.Errorf("expected a warning, got %+v", stack.events.Events())
	}
}

// A ^C stops the installer, and what follows is still recorded: the end of the run
// and the end of the command. The next command has nothing to recover.
func TestApplyWhenCanceled(t *testing.T) {
	// Given a command that is canceled once its installer started
	stack := newTestStack(t)
	stack.fakeDriver.RegisterProgram(drivertest.SucceedImage, func(ctx context.Context, _ driver.Operation, _ event.Sink) driver.Exit {
		<-ctx.Done()
		return driver.Exit{Code: 143, Message: "terminated"}
	})
	ctx, cancel := context.WithCancel(t.Context())
	stack.applier.Runner.Driver = cancelingDriver{Driver: stack.fakeDriver, cancel: cancel}

	// When it applies its plan
	result, err := stack.applier.Apply(ctx, newUpPlan(newAPINode(plan.ActionInstall)), newBundlesWithNetwork(t), load.InstalledBundles{})
	if err != nil {
		t.Fatal(err)
	}

	// Then the run is recorded canceled, and the command failed
	stackRecords := stack.applier.Recorder.StackRecords()
	lastRun := stackRecords.Installations["api"].LastRun()
	if lastRun.Status != records.Canceled {
		t.Errorf("expected the run canceled, got %+v", lastRun)
	}
	if result.Status != records.Failed || stackRecords.LastOperation.Status != records.Failed {
		t.Errorf("expected the command failed, got %q, recorded %q", result.Status, stackRecords.LastOperation.Status)
	}
	if stack.hasWarning("is not recorded") {
		t.Errorf("expected the installer start recorded, got %+v", stack.events.Events())
	}
}

// unsafeNetworkManager returns an error with an escape sequence.
type unsafeNetworkManager struct {
	orchestrator.NetworkManager
}

func (unsafeNetworkManager) CreateNetwork(context.Context, target.Network) error {
	return errors.New("no pool\x1b[2J")
}

// An error may quote what a target wrote: it must not control the terminal.
func TestApplySanitizesTheErrorOfANode(t *testing.T) {
	stack := newTestStack(t)
	stack.applier.NetworkManager = unsafeNetworkManager{stack.applier.NetworkManager}
	result, err := stack.applier.Apply(t.Context(), newUpPlan(newNetworkNode(plan.ActionCreate)), newBundlesWithNetwork(t), load.InstalledBundles{})
	if err != nil {
		t.Fatal(err)
	}
	nodeError := result.Nodes[0].Error
	if !strings.Contains(nodeError, "no pool") || strings.Contains(nodeError, "\x1b") {
		t.Errorf("expected the error without its escape sequence, got %q", nodeError)
	}
}

// The records would say that the command still runs.
func TestApplyWhenThePlanHasACycle(t *testing.T) {
	stack := newTestStack(t)
	node := newAPINode(plan.ActionInstall)
	node.DependsOn = []string{node.ID}

	_, err := stack.applier.Apply(t.Context(), newUpPlan(node), newBundlesWithNetwork(t), load.InstalledBundles{})
	if err == nil {
		t.Fatal("expected the plan to be refused")
	}
	if got := stack.applier.Recorder.StackRecords().LastOperation.Status; got != records.Failed {
		t.Errorf("expected a failed command, got %s", got)
	}
}
