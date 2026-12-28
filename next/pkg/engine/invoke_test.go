package engine

import (
	"bytes"
	"context"
	"errors"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/manifest"
	"github.com/sntns/nemo/next/pkg/orchestrator"
	"github.com/sntns/nemo/next/pkg/orchestrator/orchestratortest"
	"github.com/sntns/nemo/next/pkg/plan"
	"github.com/sntns/nemo/next/pkg/records"
	"github.com/sntns/nemo/next/pkg/records/memory"
	"github.com/sntns/nemo/next/pkg/status"
)

// getStatusAnswer returns what a person reads of the status of an installation, or the
// error if there is none.
func (w *fakeWorld) getStatusAnswer(t *testing.T, stack Stack, installationName string, callerInputs manifest.CallerInputs) string {
	t.Helper()
	result, err := w.engine.Invoke(t.Context(), stack, installationName, status.Action, InvokeOptions{CallerInputs: callerInputs})
	if err != nil {
		return err.Error()
	}
	report, err := status.Parse([]byte(result.Outputs[status.Output]))
	if err != nil {
		t.Fatalf("%+v: %v", result, err)
	}
	return strings.Join(report.FormatLines(), "\n")
}

const manifestWithVault = `
schemaVersion: 1
name: shop
target:
  orchestrator: swarm
remote: docker://registry.example.com/shop/{{.Component}}:{{.Version}}
credentials:
  - name: token
    source:
      env: VAULT_TOKEN
installations:
  - name: vault
    bundle:
      version: 1.0.0
    parameters:
      size: small
`

// The actions seal and wipe modify. The actions help and wipe need no installation.
const vaultBundleJSON = `{
	"definitions": {
		"text": {"type": "string"},
		"secret": {"type": "string", "writeOnly": true}
	},
	"parameters": {
		"size": {
			"definition": "text",
			"destination": {"env": "SIZE"}
		},
		"grace": {
			"definition": "text",
			"destination": {"env": "GRACE"},
			"applyTo": ["seal", "look"]
		}
	},
	"credentials": {
		"token": {"env": "TOKEN", "required": true}
	},
	"actions": {
		"io.cnab.status": {},
		"look": {},
		"seal": {"modifies": true},
		"help": {"stateless": true},
		"wipe": {"stateless": true, "modifies": true}
	},
	"outputs": {
		"receipt": {
			"definition": "text",
			"path": "/cnab/app/outputs/receipt"
		},
		"key": {
			"definition": "secret",
			"path": "/cnab/app/outputs/key"
		}
	},
	"custom": {}
}`

// vaultWorld is a world whose stack has one installation, vault, whose bundle has actions
// of its own.
type vaultWorld struct {
	*fakeWorld
	recordsStore *memory.Store
	// environments are those of the last run of each action.
	environments map[string]map[string]string
	// exit is how the next runs end.
	exit driver.Exit
}

func newVaultWorld(t *testing.T) *vaultWorld {
	t.Helper()
	t.Setenv("VAULT_TOKEN", "t0k3n")
	world := &vaultWorld{
		fakeWorld:    newFakeWorld(t),
		recordsStore: memory.New(nil),
		environments: map[string]map[string]string{},
	}
	pushForeignBundle(t, world.fakeWorld, "vault", "1.0.0", decodeBundleDocument(t, vaultBundleJSON))
	world.driver.RegisterProgram("registry.example.com/shop/vault:1.0.0-installer", func(_ context.Context, operation driver.Operation, _ event.Sink) driver.Exit {
		world.environments[operation.Action] = operation.Environment
		if operation.Action == "seal" {
			_, err := world.recordsStore.Lock(t.Context(), records.LockInfo{ID: "01OTHER"})
			if err == nil {
				t.Error("expected seal to run under the lock of the stack")
			}
		}
		return world.exit
	})
	return world
}

func (w *vaultWorld) newStack(t *testing.T) Stack {
	t.Helper()
	return Stack{
		Manifest: decodeManifest(t, manifestWithVault),
		Records:  w.recordsStore,
	}
}

// installVault installs vault, and returns its stack.
func (w *vaultWorld) installVault(t *testing.T) Stack {
	t.Helper()
	shop := w.newStack(t)
	_, err := w.engine.Up(t.Context(), shop, UpOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return shop
}

func (w *vaultWorld) loadVaultInstallation(t *testing.T) *records.Installation {
	t.Helper()
	return loadStackRecords(t, w.fakeWorld, w.newStack(t)).Installations["vault"]
}

func TestInvokeReadOnlyAction(t *testing.T) {
	// Given an installed vault, whose manifest changed since, while another command runs
	world := newVaultWorld(t)
	shop := world.installVault(t)
	shop.Manifest.Installations[0].Parameters["size"] = manifest.NewLiteralValue("large")
	world.exit = driver.Exit{Outputs: map[string][]byte{
		"receipt": []byte("for t0k3n\x1b[1m\r\n"),
		"key":     []byte("k3y"),
	}}
	documentBefore := world.recordsStore.Document()
	lockID, err := world.recordsStore.Lock(t.Context(), records.LockInfo{
		ID:        "01UP",
		Operation: "up",
	})
	if err != nil {
		t.Fatal(err)
	}

	// When an action that modifies nothing is invoked
	result, err := world.engine.Invoke(t.Context(), shop, "vault", "look", InvokeOptions{
		CallerInputs: manifest.CallerInputs{
			Parameters: map[string]manifest.Value{"grace": manifest.NewLiteralValue("10s")},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	err = world.recordsStore.Unlock(t.Context(), lockID)
	if err != nil {
		t.Fatal(err)
	}

	// Then it has the inputs of the last install, and those of the caller
	expectedEnvironment := map[string]string{
		"SIZE":          "small",
		"GRACE":         "10s",
		"TOKEN":         "t0k3n",
		"CNAB_ACTION":   "look",
		"CNAB_REVISION": world.loadVaultInstallation(t).LastRun().ID,
	}
	for variableName, expectedValue := range expectedEnvironment {
		if got := world.environments["look"][variableName]; got != expectedValue {
			t.Errorf("expected %s to be %q, got %q", variableName, expectedValue, got)
		}
	}

	// And its outputs are given as they are, and with no secret nor escape sequence to a person
	expectedOutputs := map[string]records.Value{
		"receipt": "for t0k3n\x1b[1m\r\n",
		"key":     "k3y",
	}
	if !maps.Equal(result.Outputs, expectedOutputs) {
		t.Errorf("expected the outputs %q, got %q", expectedOutputs, result.Outputs)
	}
	expectedDisplayedOutputs := map[string]string{
		"receipt": "for ****\uFFFD\n",
		"key":     "(sensitive)",
	}
	if !maps.Equal(result.DisplayedOutputs, expectedDisplayedOutputs) {
		t.Errorf("expected the displayed outputs %q, got %q", expectedDisplayedOutputs, result.DisplayedOutputs)
	}

	// And it leaves no trace
	if got := world.recordsStore.Document(); !bytes.Equal(got, documentBefore) {
		t.Errorf("expected the records %s, got %s", documentBefore, got)
	}
	runObjects, err := world.driver.List(t.Context(), "shop", testTargetID)
	if err != nil {
		t.Fatal(err)
	}
	hasLookRunObject := slices.ContainsFunc(runObjects, func(runObject driver.RunObject) bool {
		return runObject.Action == "look"
	})
	if hasLookRunObject {
		t.Errorf("expected the run object of look removed, got %+v", runObjects)
	}
}

func TestInvokeLostOutput(t *testing.T) {
	world := newVaultWorld(t)
	shop := world.installVault(t)
	world.exit = driver.Exit{LostOutputs: []string{"receipt"}}

	_, err := world.engine.Invoke(t.Context(), shop, "vault", "look", InvokeOptions{})
	const expectedError = "vault: look failed: outputs lost: receipt"
	if err == nil || err.Error() != expectedError {
		t.Errorf("expected the error %q, got %v", expectedError, err)
	}
	runObjects, err := world.driver.List(t.Context(), "shop", testTargetID)
	if err != nil {
		t.Fatal(err)
	}
	hasLookRunObject := slices.ContainsFunc(runObjects, func(runObject driver.RunObject) bool {
		return runObject.Action == "look"
	})
	if hasLookRunObject {
		t.Errorf("expected the run object of look removed, got %+v", runObjects)
	}
}

func TestInvokeStatus(t *testing.T) {
	world := newVaultWorld(t)
	shop := world.installVault(t)

	// JSON may hide an escape sequence, and a secret.
	world.exit = driver.Exit{Outputs: map[string][]byte{
		"status": []byte(`{
			"status": "Failed",
			"message": "\u001b]52;c;cHduZWQ=\u0007for \u0074\u0030k3n",
			"components": {
				"\u001b[2Jseal": {"status": "Ready"}
			}
		}`),
	}}
	result, err := world.engine.Invoke(t.Context(), shop, "vault", status.Action, InvokeOptions{})
	if err != nil {
		t.Fatal(err)
	}
	expectedReport := &status.Report{
		Status:  status.Failed,
		Message: "for ****",
		Components: map[string]status.Report{
			"seal": {Status: status.Ready},
		},
	}
	if !reflect.DeepEqual(result.Status, expectedReport) {
		t.Errorf("expected the status %+v, got %+v", expectedReport, result.Status)
	}

	// An output that is no status is shown as any other.
	world.exit = driver.Exit{Outputs: map[string][]byte{"status": []byte("fine")}}
	result, err = world.engine.Invoke(t.Context(), shop, "vault", status.Action, InvokeOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != nil {
		t.Errorf("expected no status, got %+v", result.Status)
	}
	if got := result.DisplayedOutputs[status.Output]; got != "fine" {
		t.Errorf("expected the output %q, got %q", "fine", got)
	}
}

// An action runs an installer: a target that does not take the installer of an up does
// not take it either.
func TestInvokeUnsupportedInstaller(t *testing.T) {
	world := newFakeWorld(t)
	world.bundles.pushBundle(t, "database", "16.2.0", decodeBundleDocument(t, `{
		"actions": {
			"help": {"stateless": true}
		}
	}`))
	world.wrapOrchestrator(func(fakeOrchestrator *orchestratortest.FakeOrchestrator) orchestrator.Orchestrator {
		return orchestratortest.WithoutOptionalInterfaces(fakeOrchestrator)
	})
	shop := Stack{Manifest: decodeManifest(t, shopManifest)}

	_, planError := world.engine.PlanUp(t.Context(), shop, UpOptions{Installations: []string{"database"}})
	if planError == nil {
		t.Fatal("expected the plan to be refused")
	}
	_, invokeError := world.engine.Invoke(t.Context(), shop, "database", "help", InvokeOptions{})
	if !errors.Is(invokeError, errdefs.ErrUnsupported) {
		t.Fatalf("expected ErrUnsupported, got %v", invokeError)
	}
	if invokeError.Error() != planError.Error() {
		t.Errorf("expected the error of the plan %q, got %q", planError, invokeError)
	}
	if got := world.listActions(); len(got) > 0 {
		t.Errorf("expected no installer run, got %v", got)
	}
}

func TestInvokeModifyingActionOnLockedStack(t *testing.T) {
	world := newVaultWorld(t)
	world.engine.lockTimeout = 0
	shop := world.installVault(t)
	_, err := world.recordsStore.Lock(t.Context(), records.LockInfo{
		ID:        "01UP",
		Operation: "up",
		Who:       "ana@mac",
	})
	if err != nil {
		t.Fatal(err)
	}

	_, err = world.engine.Invoke(t.Context(), shop, "vault", "seal", InvokeOptions{})
	const expectedError = "stack shop is locked by nemo up, run by ana@mac"
	if err == nil || !strings.Contains(err.Error(), expectedError) {
		t.Fatalf("expected the error %q, got %v", expectedError, err)
	}
}

// The run is recorded, and what is installed does not change.
func TestInvokeModifyingAction(t *testing.T) {
	world := newVaultWorld(t)
	world.engine.lockTimeout = 0
	shop := world.installVault(t)
	installedVault := world.loadVaultInstallation(t)

	// The two actions run one after the other, on the same installation.
	tests := []struct {
		name              string
		exit              driver.Exit
		expectedRunStatus records.RunStatus
		expectedError     string
	}{
		{
			name:              "action that succeeds",
			exit:              driver.Exit{Outputs: map[string][]byte{"receipt": []byte("sealed")}},
			expectedRunStatus: records.Succeeded,
		},
		{
			name: "action that fails",
			exit: driver.Exit{
				Code:    3,
				Message: "no quorum",
			},
			expectedRunStatus: records.Failed,
			expectedError:     "vault: seal failed: no quorum",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			world.exit = tc.exit
			_, err := world.engine.Invoke(t.Context(), shop, "vault", "seal", InvokeOptions{})
			if tc.expectedError == "" && err != nil {
				t.Fatal(err)
			}
			if tc.expectedError != "" && (err == nil || err.Error() != tc.expectedError) {
				t.Fatalf("expected the error %q, got %v", tc.expectedError, err)
			}

			// The run is recorded.
			vault := world.loadVaultInstallation(t)
			lastRun := vault.LastRun()
			if lastRun.Action != "seal" {
				t.Errorf("expected the run of seal, got %s", lastRun.Action)
			}
			if lastRun.Status != tc.expectedRunStatus {
				t.Errorf("expected the run %s, got %s", tc.expectedRunStatus, lastRun.Status)
			}
			if lastRun.Version != "1.0.0" {
				t.Errorf("expected the version 1.0.0, got %s", lastRun.Version)
			}
			if lastRun.Ended.IsZero() {
				t.Error("expected the end of the run, got none")
			}
			if got := world.environments["seal"]["CNAB_REVISION"]; got != lastRun.ID {
				t.Errorf("expected the installer to get the run %s, got %s", lastRun.ID, got)
			}
			if lastRun.ID == installedVault.LastRun().ID {
				t.Errorf("expected another run than the install %s", lastRun.ID)
			}

			// Its output too, even once another run failed.
			receipt := vault.Outputs["receipt"].Value
			if receipt == nil {
				t.Fatalf("expected the output receipt, got %+v", vault.Outputs)
			}
			if *receipt != "sealed" {
				t.Errorf("expected the receipt %q, got %q", "sealed", *receipt)
			}

			// What is installed is the same.
			if !vault.Installed {
				t.Error("expected vault installed")
			}
			if vault.LastAppliedRun != installedVault.LastAppliedRun {
				t.Errorf("expected the last applied run %+v, got %+v", installedVault.LastAppliedRun, vault.LastAppliedRun)
			}
			if vault.Bundle.Digest != installedVault.Bundle.Digest {
				t.Errorf("expected the bundle %s, got %s", installedVault.Bundle.Digest, vault.Bundle.Digest)
			}
			if !maps.EqualFunc(vault.Inputs.Parameters, installedVault.Inputs.Parameters, records.InputValue.Equal) {
				t.Errorf("expected the parameters %+v, got %+v", installedVault.Inputs.Parameters, vault.Inputs.Parameters)
			}
			nextPlan, err := world.engine.PlanUp(t.Context(), shop, UpOptions{Policy: plan.PolicyOnChange})
			if err != nil {
				t.Fatal(err)
			}
			if len(nextPlan.Nodes) > 0 {
				t.Errorf("expected no change in the next plan, got %s", nextPlan)
			}
		})
	}

	// The caller may keep the records itself, and save them once the command ended: the run
	// object of the last run stays until the next command.
	runObjects, err := world.driver.List(t.Context(), "shop", testTargetID)
	if err != nil {
		t.Fatal(err)
	}
	if len(runObjects) != 1 {
		t.Errorf("expected the run object of the last run alone, got %+v", runObjects)
	}
}

func TestInvokeRefusedAction(t *testing.T) {
	tests := []struct {
		name             string
		installationName string
		action           string
		parameters       map[string]manifest.Value
		change           func(t *testing.T, world *vaultWorld, shop *Stack)
		expectedError    error
		expectedMessage  string
	}{
		{
			name:             "unknown action",
			installationName: "vault",
			action:           "unseal",
			expectedError:    errdefs.ErrNotFound,
			expectedMessage:  "vault: bundle registry.example.com/shop/vault:1.0.0 does not declare the action unseal (declared actions: help, io.cnab.status, look, seal, wipe)",
		},
		{
			name:             "action of CNAB",
			installationName: "vault",
			action:           "upgrade",
			expectedError:    errdefs.ErrInvalid,
			expectedMessage:  "the action upgrade cannot be invoked",
		},
		{
			name:             "unknown installation",
			installationName: "vualt",
			action:           "seal",
			expectedError:    errdefs.ErrNotFound,
			expectedMessage:  "installation vualt not found in ",
		},
		{
			name:             "installation on another target",
			installationName: "vault",
			action:           "look",
			change: func(t *testing.T, world *vaultWorld, shop *Stack) {
				// This bundle leaves nothing on a Docker: its run has no target. It has one on a cluster.
				changeStackRecords(t, world.fakeWorld, *shop, func(stackRecords *records.StackRecords) {
					stackRecords.Installations["vault"].LastAppliedRun.Target = testTargetID
				})
				replaceTarget(world.fakeWorld, records.TargetID{Kind: "swarm", ID: "p7q1"})
			},
			expectedError:   errdefs.ErrPrecondition,
			expectedMessage: "vault is installed on swarm k2x9, but the current target is swarm p7q1",
		},
		{
			name:             "missing credential",
			installationName: "vault",
			action:           "look",
			change: func(_ *testing.T, _ *vaultWorld, shop *Stack) {
				shop.Manifest.Credentials = nil
			},
			expectedError:   errdefs.ErrPrecondition,
			expectedMessage: "vault: look: required credentials were not provided: token",
		},
		{
			name:             "unknown parameter",
			installationName: "vault",
			action:           "look",
			parameters:       map[string]manifest.Value{"gracee": manifest.NewLiteralValue("1s")},
			expectedError:    errdefs.ErrInvalid,
			expectedMessage:  "parameter gracee, given to this command, is not declared by vault",
		},
		{
			name:             "installer at work",
			installationName: "vault",
			action:           "seal",
			change: func(_ *testing.T, world *vaultWorld, _ *Stack) {
				addRunObject(world.fakeWorld, "vault", "01UP", "upgrade", driver.StateRunning, driver.Exit{})
			},
			expectedError:   errdefs.ErrPrecondition,
			expectedMessage: "vault: the installer is still running (nemo-run.shop.vault.",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			world := newVaultWorld(t)
			world.engine.lockTimeout = 0
			shop := world.installVault(t)
			if tc.change != nil {
				tc.change(t, world, &shop)
			}
			actionCount := len(world.listActions())

			_, err := world.engine.Invoke(t.Context(), shop, tc.installationName, tc.action, InvokeOptions{
				CallerInputs: manifest.CallerInputs{Parameters: tc.parameters},
			})
			if !errors.Is(err, tc.expectedError) {
				t.Fatalf("expected the error %v, got %v", tc.expectedError, err)
			}
			if !strings.Contains(err.Error(), tc.expectedMessage) {
				t.Errorf("expected the message %q, got %v", tc.expectedMessage, err)
			}
			if got := world.listActions()[actionCount:]; len(got) > 0 {
				t.Errorf("expected no installer run, got %v", got)
			}
		})
	}
}

func TestInvokeWithoutInstallation(t *testing.T) {
	world := newVaultWorld(t)
	shop := world.newStack(t)
	shop.Manifest.Credentials[0].Source.Value = "NOT_SET_HERE"

	// A stateless action runs, without the credential that cannot be read, and leaves no trace.
	_, err := world.engine.Invoke(t.Context(), shop, "vault", "help", InvokeOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if got := world.environments["help"]["SIZE"]; got != "small" {
		t.Errorf("expected the size small, got %q", got)
	}
	if got := world.environments["help"]["TOKEN"]; got != "" {
		t.Errorf("expected no token, got %q", got)
	}
	if got := world.recordsStore.Document(); got != nil {
		t.Errorf("expected no records, got %s", got)
	}

	// Another action is refused, and one that modifies too, even if it is stateless.
	for _, action := range []string{"look", "seal", "wipe"} {
		_, err := world.engine.Invoke(t.Context(), shop, "vault", action, InvokeOptions{})
		if !errors.Is(err, errdefs.ErrPrecondition) {
			t.Errorf("%s: expected ErrPrecondition, got %v", action, err)
			continue
		}
		if !strings.Contains(err.Error(), "vault is not installed") {
			t.Errorf("%s: expected the message %q, got %v", action, "vault is not installed", err)
		}
	}
}

func TestInvokeStatelessActionWithCredential(t *testing.T) {
	world := newVaultWorld(t)
	shop := world.installVault(t)

	_, err := world.engine.Invoke(t.Context(), shop, "vault", "help", InvokeOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if got := world.environments["help"]["TOKEN"]; got != "t0k3n" {
		t.Errorf("expected the token of the manifest, got %q", got)
	}
}

// The action runs on what is installed now: the end of the killed run is recorded first.
func TestInvokeAfterKill(t *testing.T) {
	// Given an upgrade that ended after its nemo was killed
	world := newVaultWorld(t)
	shop := world.installVault(t)
	recordKilledRun(t, world.fakeWorld, world.recordsStore, "vault", "1.0.0", "01KILLED", "upgrade")
	addRunObject(world.fakeWorld, "vault", "01KILLED", "upgrade", driver.StateExited, driver.Exit{})

	// When an action that modifies is invoked
	_, err := world.engine.Invoke(t.Context(), shop, "vault", "seal", InvokeOptions{})
	if err != nil {
		t.Fatal(err)
	}

	// Then the upgrade is recorded before the action, with a warning
	var recordedRuns []string
	for _, run := range world.loadVaultInstallation(t).Runs {
		recordedRuns = append(recordedRuns, run.Action+" "+string(run.Status))
	}
	expectedRuns := []string{"install succeeded", "upgrade succeeded", "seal succeeded"}
	if !slices.Equal(recordedRuns, expectedRuns) {
		t.Errorf("expected the runs %v, got %v", expectedRuns, recordedRuns)
	}
	isReported := slices.ContainsFunc(world.events.Events(), func(emittedEvent event.Event) bool {
		return emittedEvent.NodeID == "installation:vault" &&
			strings.Contains(emittedEvent.Text, "the last upgrade ended while nemo was not running, with status succeeded")
	})
	if !isReported {
		t.Errorf("expected an event about the killed upgrade, got %+v", world.events.Events())
	}
}
