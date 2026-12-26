package recovery_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/go-containerregistry/pkg/authn"

	"github.com/sntns/nemo/next/internal/load"
	"github.com/sntns/nemo/next/pkg/bundle"
	"github.com/sntns/nemo/next/pkg/contract"
	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/manifest"
	"github.com/sntns/nemo/next/pkg/records"
	"github.com/sntns/nemo/next/pkg/target"
)

// A run object is the only copy of the end of its run: it is removable once this end
// is recorded, and not before.
func TestRecoverRuns(t *testing.T) {
	// The records have the install 01INSTALLED of api and, in some cases, the upgrade
	// 01KILLED, whose nemo was killed.
	killedRun := newRunObject("01KILLED")
	runningKilledRun := newRunObject("01KILLED")
	runningKilledRun.State = driver.StateRunning
	otherRun := newRunObject("01OTHER")
	runningOtherRun := newRunObject("01OTHER")
	runningOtherRun.State = driver.StateRunning
	ghostRun := newRunObject("01GHOST")
	ghostRun.Installation = "ghost"
	ghostUninstall := newRunObject("01GHOST")
	ghostUninstall.Installation = "ghost"
	ghostUninstall.Action = records.ActionUninstall
	recordedRun := newRunObject("01INSTALLED")
	statusRun := newRunObject("01STATUS")
	statusRun.Modifies = false
	oldStatusRun := newRunObject("01STATUS")
	oldStatusRun.Modifies = false
	oldStatusRun.CreatedAt = time.Now().Add(-2 * time.Hour)
	oldStatusRun.EndedAt = time.Now().Add(-90 * time.Minute)
	runningStatusRun := newRunObject("01STATUS")
	runningStatusRun.Modifies = false
	runningStatusRun.State = driver.StateRunning

	tests := []struct {
		name string
		// isPending is true if the records have the pending run 01KILLED, and
		// installerStarted if they say that its installer started.
		isPending        bool
		installerStarted bool
		// runObject is on the target, unless it is nil. It ended with exit.
		runObject *driver.RunObject
		exit      driver.Exit

		// expectedLastRun is the last run of api: its ID, its status and its message.
		expectedLastRun   string
		expectedRemovable bool
		expectedRunning   bool
		expectedNote      string
		expectedWarning   string
	}{
		{
			name:              "succeeded",
			isPending:         true,
			installerStarted:  true,
			runObject:         &killedRun,
			expectedLastRun:   "01KILLED succeeded",
			expectedRemovable: true,
			expectedNote:      "the last upgrade ended while nemo was not running, with status succeeded, which is now recorded (run 01KILLED)",
		},
		{
			name:              "succeeded, and its start is not recorded",
			isPending:         true,
			runObject:         &killedRun,
			expectedLastRun:   "01KILLED succeeded",
			expectedRemovable: true,
			expectedNote:      "the last upgrade ended while nemo was not running, with status succeeded, which is now recorded (run 01KILLED)",
		},
		{
			name:              "failed",
			isPending:         true,
			installerStarted:  true,
			runObject:         &killedRun,
			exit:              driver.Exit{Code: 1, Message: "no space"},
			expectedLastRun:   "01KILLED failed: no space",
			expectedRemovable: true,
			expectedNote:      "the last upgrade ended while nemo was not running, with status failed, which is now recorded (run 01KILLED)",
		},
		{
			name:             "still running",
			isPending:        true,
			installerStarted: true,
			runObject:        &runningKilledRun,
			expectedLastRun:  "01KILLED running",
			expectedRunning:  true,
		},
		{
			name:              "created and never started",
			isPending:         true,
			runObject:         &killedRun,
			exit:              driver.Exit{Code: -1, Message: "the installer never started", NeverStarted: true},
			expectedLastRun:   "01KILLED failed: the installer never started",
			expectedRemovable: true,
			expectedNote:      "the last upgrade did not start its installer, so nothing changed (run 01KILLED)",
		},
		{
			name:             "nothing left, and its installer had started",
			isPending:        true,
			installerStarted: true,
			expectedLastRun:  "01KILLED failed: the result is lost, because the installer is no longer on the target; outputs lost: state",
			expectedNote:     "the last upgrade is recorded as failed: the result is lost, because the installer is no longer on the target; outputs lost: state (run 01KILLED)",
		},
		{
			name:            "nothing left, and its installer had not started",
			isPending:       true,
			expectedLastRun: "01KILLED failed: the installer never started",
			expectedNote:    "the last upgrade did not start its installer, so nothing changed (run 01KILLED)",
		},
		{
			name:              "already recorded",
			runObject:         &recordedRun,
			exit:              driver.Exit{Code: 1},
			expectedLastRun:   "01INSTALLED succeeded",
			expectedRemovable: true,
		},
		{
			name:              "not in the records",
			runObject:         &otherRun,
			expectedLastRun:   "01OTHER failed: the run succeeded, but its parameters and credentials are not in the records: the next up runs it again",
			expectedRemovable: true,
			expectedNote:      "the last upgrade succeeded while nemo was not running, but is recorded as failed because its parameters and credentials are not in the records: the next up runs the installer again (run 01OTHER)",
		},
		{
			name:              "succeeded, and an output is lost",
			isPending:         true,
			installerStarted:  true,
			runObject:         &killedRun,
			exit:              driver.Exit{LostOutputs: []string{"state"}},
			expectedLastRun:   "01KILLED failed: outputs lost: state",
			expectedRemovable: true,
			expectedNote:      "the last upgrade succeeded while nemo was not running, but is recorded as failed: outputs lost: state (run 01KILLED)",
		},
		{
			name:              "failed, and an output is lost",
			isPending:         true,
			installerStarted:  true,
			runObject:         &killedRun,
			exit:              driver.Exit{Code: 1, Message: "no space", LostOutputs: []string{"state"}},
			expectedLastRun:   "01KILLED failed: no space; outputs lost: state",
			expectedRemovable: true,
			expectedNote:      "the last upgrade ended while nemo was not running, with status failed: no space; outputs lost: state (run 01KILLED)",
		},
		{
			name:            "not in the records, still running",
			runObject:       &runningOtherRun,
			expectedLastRun: "01INSTALLED succeeded",
			expectedRunning: true,
		},
		{
			name:            "unknown installation",
			runObject:       &ghostRun,
			expectedLastRun: "01INSTALLED succeeded",
			expectedWarning: "neither the manifest nor the records contain installation ghost",
		},
		{
			name:              "unknown installation, uninstalled",
			runObject:         &ghostUninstall,
			expectedLastRun:   "01INSTALLED succeeded",
			expectedRemovable: true,
		},
		{
			name:            "unknown installation, whose uninstall failed",
			runObject:       &ghostUninstall,
			exit:            driver.Exit{Code: 1},
			expectedLastRun: "01INSTALLED succeeded",
			expectedWarning: "neither the manifest nor the records contain installation ghost",
		},
		{
			// The command that asked for it may still read its answer.
			name:            "recent status",
			runObject:       &statusRun,
			expectedLastRun: "01INSTALLED succeeded",
		},
		{
			name:              "old status",
			runObject:         &oldStatusRun,
			expectedLastRun:   "01INSTALLED succeeded",
			expectedRemovable: true,
		},
		{
			name:            "running status",
			runObject:       &runningStatusRun,
			expectedLastRun: "01INSTALLED succeeded",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			stack := newInstalledStack(t)
			if tc.isPending {
				stack.recordPendingRun(t, "01KILLED", records.ActionUpgrade, testTargetID, tc.installerStarted)
			}
			expectedRunObjectCount := 0
			if tc.runObject != nil {
				stack.fakeDriver.AddRunObject(*tc.runObject, tc.exit)
				expectedRunObjectCount = 1
			}
			recoveredRuns, err := stack.recoverer.RecoverRuns(t.Context(), newManifestBundles(stack.apiBundle))
			if err != nil {
				t.Fatal(err)
			}

			lastRun := stack.recordedAPI().LastRun()
			gotLastRun := fmt.Sprintf("%s %s", lastRun.ID, lastRun.Status)
			if lastRun.Message != "" {
				gotLastRun += ": " + lastRun.Message
			}
			if gotLastRun != tc.expectedLastRun {
				t.Errorf("expected the last run %q, got %q", tc.expectedLastRun, gotLastRun)
			}
			if isRemovable := len(recoveredRuns.RemovableRunObjects) == 1; isRemovable != tc.expectedRemovable {
				t.Errorf("expected removable: %v, got %v", tc.expectedRemovable, recoveredRuns.RemovableRunObjects)
			}
			if isRunning := len(recoveredRuns.RunningInstallers) == 1; isRunning != tc.expectedRunning {
				t.Errorf("expected running: %v, got %v", tc.expectedRunning, recoveredRuns.RunningInstallers)
			}
			var notes []string
			for _, note := range recoveredRuns.Notes {
				notes = append(notes, note.Summary)
			}
			if gotNote := strings.Join(notes, "\n"); gotNote != tc.expectedNote {
				t.Errorf("expected the note %q, got %q", tc.expectedNote, gotNote)
			}
			if tc.expectedWarning == "" && len(recoveredRuns.Warnings) > 0 {
				t.Errorf("expected no warning, got %v", recoveredRuns.Warnings)
			}
			if tc.expectedWarning != "" && (len(recoveredRuns.Warnings) != 1 || !strings.Contains(recoveredRuns.Warnings[0].Summary, tc.expectedWarning)) {
				t.Errorf("expected the warning %q, got %v", tc.expectedWarning, recoveredRuns.Warnings)
			}

			// The caller removes the run objects, once the plan is accepted.
			runObjects, err := stack.fakeDriver.List(t.Context(), "shop", testTargetID)
			if err != nil {
				t.Fatal(err)
			}
			if len(runObjects) != expectedRunObjectCount {
				t.Errorf("expected %d run objects left, got %v", expectedRunObjectCount, runObjects)
			}
		})
	}
}

// A run that started when the stack needed no target is recovered on any target.
func TestRecoverRunsWithoutTarget(t *testing.T) {
	tests := []struct {
		name         string
		hasRunObject bool
	}{
		{
			name:         "ended",
			hasRunObject: true,
		},
		{
			name:         "nothing left",
			hasRunObject: false,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			stack := newInstalledStack(t)
			stack.recordPendingRun(t, "01KILLED", records.ActionUpgrade, records.TargetID{}, false)
			if tc.hasRunObject {
				runObject := newRunObject("01KILLED")
				runObject.Target = target.Identity{}
				stack.fakeDriver.AddRunObject(runObject, driver.Exit{})
			}
			if _, err := stack.recoverer.RecoverRuns(t.Context(), newManifestBundles(stack.apiBundle)); err != nil {
				t.Fatal(err)
			}
			api := stack.recordedAPI()
			if api.PendingRun != nil || api.LastRun().ID != "01KILLED" {
				t.Errorf("expected the end of 01KILLED recorded, got %+v", api)
			}
		})
	}
}

// A run of another target is not lost because this target has no trace of it.
func TestRecoverRunsLeavesTheRunsOfAnotherTarget(t *testing.T) {
	stack := newInstalledStack(t)
	otherTargetID := records.TargetID{Kind: "swarm", ID: "two"}
	stack.recordPendingRun(t, "01THERE", records.ActionUpgrade, otherTargetID, true)
	if _, err := stack.recoverer.RecoverRuns(t.Context(), newManifestBundles(stack.apiBundle)); err != nil {
		t.Fatal(err)
	}
	if lastRun := stack.recordedAPI().LastRun(); lastRun.Status != records.Running {
		t.Errorf("expected 01THERE still running, got %+v", lastRun)
	}
}

// If the end of a run cannot be read now, the command stops, and the run object stays
// for the next one.
func TestRecoverRunsWhenTheEndCannotBeRead(t *testing.T) {
	tests := []struct {
		name            string
		waitError       error
		isBundleMissing bool
		expectedError   string
	}{
		{
			name:          "the target does not answer",
			waitError:     errors.New("connection reset by peer"),
			expectedError: "(the installer stays on the target)",
		},
		{
			name:            "the records do not have its bundle",
			isBundleMissing: true,
			expectedError:   "do not contain the bundle.json with the digest sha256:aa",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			stack := newInstalledStack(t)
			stack.recordPendingRun(t, "01KILLED", records.ActionUpgrade, testTargetID, true)
			stack.fakeDriver.AddRunObject(newRunObject("01KILLED"), driver.Exit{})
			if tc.waitError != nil {
				stack.recoverer.Runner.Driver = unreadableDriver{Driver: stack.fakeDriver, waitError: tc.waitError}
			}
			if tc.isBundleMissing {
				stack.removeRecordedBundles(t)
			}
			recoveredRuns, err := stack.recoverer.RecoverRuns(t.Context(), newManifestBundles(stack.apiBundle))

			if err == nil || !strings.Contains(err.Error(), tc.expectedError) {
				t.Errorf("expected the error %q, got %v", tc.expectedError, err)
			}
			if len(recoveredRuns.RemovableRunObjects) > 0 {
				t.Errorf("expected nothing removable, got %v", recoveredRuns.RemovableRunObjects)
			}
			if lastRun := stack.recordedAPI().LastRun(); lastRun.Status != records.Running {
				t.Errorf("expected 01KILLED still running, got %+v", lastRun)
			}
		})
	}
}

// A run object that is gone before it is read was read by its own nemo: its run is
// not lost, and is not recorded here.
func TestRecoverRunsWhenTheRunObjectIsGone(t *testing.T) {
	stack := newInstalledStack(t)
	stack.fakeDriver.AddRunObject(newRunObject("01OTHER"), driver.Exit{})
	stack.recoverer.Runner.Driver = unreadableDriver{Driver: stack.fakeDriver, waitError: errdefs.ErrNotFound}
	recoveredRuns, err := stack.recoverer.RecoverRuns(t.Context(), newManifestBundles(stack.apiBundle))
	if err != nil {
		t.Fatal(err)
	}
	if len(recoveredRuns.RemovableRunObjects) > 0 || len(recoveredRuns.Notes) > 0 {
		t.Errorf("expected nothing recovered, got %+v", recoveredRuns)
	}
	if lastRun := stack.recordedAPI().LastRun(); lastRun.ID != "01INSTALLED" {
		t.Errorf("expected the last run 01INSTALLED, got %+v", lastRun)
	}
}

// loggedInKeychain has the same login for every registry.
type loggedInKeychain struct{}

func (loggedInKeychain) Resolve(authn.Resource) (authn.Authenticator, error) {
	return &authn.Basic{Username: "ci", Password: "r3gistry"}, nil
}

// The secrets of a run are masked in its message: its parameters, the login of its
// registry, and the key of the target.
func TestRecoverRunsMasksSecrets(t *testing.T) {
	stack := newTestStack(t)
	stack.recoverer.OperationBuilder.Keychain = loggedInKeychain{}
	bundleJSON := strings.Replace(apiJSON, `"parameters": {`, `"parameters": {"nemo-registry-auth": {"definition": "secret", "destination": {"path": "/auth"}}, `, 1)
	nemoBuiltBundle := newBundle(t, "sha256:aa", bundleJSON)
	nemoBuiltBundle.ContractVersion = contract.Version
	installRun := newRunObject("01OTHER")
	installRun.Action = records.ActionInstall
	stack.fakeDriver.AddRunObject(installRun, driver.Exit{Code: 1, Message: "refused: hunter2, r3gistry, k3y"})

	if _, err := stack.recoverer.RecoverRuns(t.Context(), newManifestBundles(nemoBuiltBundle)); err != nil {
		t.Fatal(err)
	}
	if lastRun := stack.recordedAPI().LastRun(); !strings.Contains(lastRun.Message, "refused: ****, ****, ****") {
		t.Errorf("expected the secrets masked, got %+v", lastRun)
	}
}

// bundleSource gives one bundle, whatever the address.
type bundleSource struct {
	bundle load.Bundle
}

func (s bundleSource) Pull(context.Context, string, string) (bundle.PulledBundle, error) {
	return bundle.PulledBundle{
		Address: s.bundle.Address,
		Digest:  s.bundle.Digest,
		JSON:    s.bundle.JSON,
	}, nil
}

// A run that the records do not have is recorded with the bundle and the inputs that
// are the closest to it: a later uninstall uses them.
func TestRecoverRunsChoosesTheBundleOfAnUnrecordedRun(t *testing.T) {
	tests := []struct {
		name string
		// recordedActions are the runs that the records have, of the bundle sha256:aa. The
		// manifest has sha256:bb.
		recordedActions []string
		// isLoaded is true if the command has loaded the bundle of the manifest.
		isLoaded        bool
		isBundleMissing bool
		expectedDigest  string
		expectedInputs  bool
		expectedError   string
	}{
		{
			name:            "installed",
			recordedActions: []string{records.ActionInstall},
			isLoaded:        true,
			expectedDigest:  "sha256:aa",
			expectedInputs:  true,
		},
		{
			name:            "uninstalled",
			recordedActions: []string{records.ActionInstall, records.ActionUninstall},
			isLoaded:        true,
			expectedDigest:  "sha256:bb",
			expectedInputs:  true,
		},
		{
			name:            "installed, and the command does not name it",
			recordedActions: []string{records.ActionInstall},
			expectedDigest:  "sha256:aa",
			expectedInputs:  true,
		},
		{
			name:           "never recorded, and the command does not name it",
			expectedDigest: "sha256:bb",
		},
		{
			name:            "installed, and the records do not have its bundle",
			recordedActions: []string{records.ActionInstall},
			isBundleMissing: true,
			expectedError:   "sha256:aa",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			stack := newTestStack(t)
			for i, action := range tc.recordedActions {
				stack.recordRun(t, fmt.Sprintf("0%d", i), action)
			}
			manifestBundle := newBundle(t, "sha256:bb", apiJSON)
			stack.recoverer.Manifest.Installations[0].Bundle = manifest.BundleRef{
				Repository: manifestBundle.Repository,
				Version:    manifestBundle.Version,
			}
			stack.recoverer.BundleLoader.Source = bundleSource{manifestBundle}
			manifestBundles := load.ManifestBundles{}
			if tc.isLoaded {
				manifestBundles = newManifestBundles(manifestBundle)
			}
			if tc.isBundleMissing {
				stack.removeRecordedBundles(t)
			}
			stack.fakeDriver.AddRunObject(newRunObject("01OTHER"), driver.Exit{})
			recoveredRuns, err := stack.recoverer.RecoverRuns(t.Context(), manifestBundles)

			if tc.expectedError != "" {
				if err == nil || !strings.Contains(err.Error(), tc.expectedError) {
					t.Errorf("expected the error %q, got %v", tc.expectedError, err)
				}
				if len(recoveredRuns.RemovableRunObjects) > 0 {
					t.Errorf("expected nothing removable, got %v", recoveredRuns.RemovableRunObjects)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			api := stack.recordedAPI()
			if api == nil || api.LastAppliedRun.ID != "01OTHER" {
				t.Fatalf("expected 01OTHER recorded, got %+v, with the warnings %v", api, recoveredRuns.Warnings)
			}
			if api.Bundle.Digest != tc.expectedDigest {
				t.Errorf("expected the bundle %s, got %s", tc.expectedDigest, api.Bundle.Digest)
			}
			if hasInputs := len(api.Inputs.Parameters) > 0; hasInputs != tc.expectedInputs {
				t.Errorf("expected inputs: %v, got %+v", tc.expectedInputs, api.Inputs)
			}
		})
	}
}
