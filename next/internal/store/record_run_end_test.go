package store_test

import (
	"fmt"
	"maps"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/sntns/nemo/next/internal/store"
	"github.com/sntns/nemo/next/pkg/records"
	"github.com/sntns/nemo/next/pkg/records/memory"
)

func TestRecordRun(t *testing.T) {
	ctx := t.Context()
	recordsStore := memory.New(nil)
	recorder := store.NewRecorder(newStore(recordsStore), nil, 10, time.Now)

	// recordRun records a whole run of api, and checks what the next command would
	// load at each step.
	recordRun := func(pendingRun records.PendingRun, result store.RunResult) {
		t.Helper()
		if err := recorder.RecordRunStart(ctx, "api", pendingRun, []byte(`{"name":"api"}`)); err != nil {
			t.Fatal(err)
		}
		api := loadInstallation(t, recordsStore, "api")
		if api.PendingRun == nil || api.PendingRun.ID != pendingRun.ID || api.PendingRun.InstallerStarted {
			t.Fatalf("expected the pending run %s, not started, got %+v", pendingRun.ID, api.PendingRun)
		}
		if api.LastRun().Status != records.Running {
			t.Fatalf("expected the last run running, got %+v", api.LastRun())
		}

		if err := recorder.RecordInstallerStarted(ctx, "api"); err != nil {
			t.Fatal(err)
		}
		if api := loadInstallation(t, recordsStore, "api"); !api.PendingRun.InstallerStarted {
			t.Fatal("expected the installer started")
		}

		run, err := recorder.RecordRunEnd(ctx, "api", result)
		if err != nil {
			t.Fatal(err)
		}
		lastRun := loadInstallation(t, recordsStore, "api").LastRun()
		if lastRun.ID != pendingRun.ID || lastRun.Version != pendingRun.Bundle.Version || lastRun.Ended.IsZero() {
			t.Fatalf("expected the finished run %s, got %+v", pendingRun.ID, lastRun)
		}
		if lastRun.Status != run.Status {
			t.Fatalf("expected the status %s that was returned, got %s", run.Status, lastRun.Status)
		}
	}

	install := newPendingRun("01", records.ActionInstall)
	install.Inputs.Parameters = map[string]records.InputValue{"level": records.NewPlainInput("info")}
	recordRun(install, store.RunResult{
		Status:  records.Succeeded,
		Outputs: map[string][]byte{"url": []byte("https://api"), "state": {0xff}},
	})
	api := loadInstallation(t, recordsStore, "api")
	if !api.Installed || api.LastAppliedRun.ID != "01" {
		t.Fatalf("expected api installed by run 01, got %+v", api)
	}
	if *api.Outputs["url"].Value != "https://api" || *api.Outputs["state"].Value != "\xff" {
		t.Fatalf("expected the outputs of run 01, got %+v", api.Outputs)
	}

	recordRun(newPendingRun("02", records.ActionUpgrade), store.RunResult{
		Status:      records.Failed,
		LostOutputs: []string{"url"},
	})
	api = loadInstallation(t, recordsStore, "api")
	if !api.Installed || api.LastAppliedRun.Status != records.Failed || api.Bundle.Digest != "sha256:02" {
		t.Errorf("expected api installed, with a failed upgrade, got %+v", api)
	}
	if *api.Outputs["url"].Value != "https://api" || api.Outputs["url"].LostRunID != "02" {
		t.Errorf("expected the previous url, lost by run 02, got %+v", api.Outputs["url"])
	}

	recordRun(newPendingRun("03", records.ActionUninstall), store.RunResult{Status: records.Succeeded})
	api = loadInstallation(t, recordsStore, "api")
	if api.Installed || api.IsPresent() {
		t.Errorf("expected api uninstalled, got %+v", api)
	}
}

// A custom action, and a run whose installer never started, are recorded as runs but
// do not change what is installed.
func TestRecordRunEndWithoutChange(t *testing.T) {
	tests := []struct {
		name   string
		action string
		result store.RunResult
	}{
		{
			name:   "custom action",
			action: "backup",
			result: store.RunResult{Status: records.Succeeded},
		},
		{
			name:   "failed custom action",
			action: "backup",
			result: store.RunResult{Status: records.Failed},
		},
		{
			name:   "installer never started",
			action: records.ActionUpgrade,
			result: store.RunResult{Status: records.Failed, NeverStarted: true, LostOutputs: []string{"url"}},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			recordsStore := memory.New(nil)
			recorder := store.NewRecorder(newStore(recordsStore), nil, 10, time.Now)
			install := newPendingRun("01", records.ActionInstall)
			install.Inputs.Parameters = map[string]records.InputValue{"level": records.NewPlainInput("info")}
			if err := recorder.RecordRunStart(ctx, "api", install, []byte(`{}`)); err != nil {
				t.Fatal(err)
			}
			if _, err := recorder.RecordRunEnd(ctx, "api", store.RunResult{Status: records.Succeeded}); err != nil {
				t.Fatal(err)
			}
			installedAPI := loadInstallation(t, recordsStore, "api")

			pendingRun := newPendingRun("02", tc.action)
			pendingRun.Inputs.Parameters = map[string]records.InputValue{"level": records.NewPlainInput("debug")}
			if err := recorder.RecordRunStart(ctx, "api", pendingRun, []byte(`{}`)); err != nil {
				t.Fatal(err)
			}
			if _, err := recorder.RecordRunEnd(ctx, "api", tc.result); err != nil {
				t.Fatal(err)
			}

			api := loadInstallation(t, recordsStore, "api")
			lastRun := api.LastRun()
			if lastRun.ID != "02" || lastRun.Action != tc.action || lastRun.Status != tc.result.Status {
				t.Errorf("expected the last run %s %s, got %+v", tc.action, tc.result.Status, lastRun)
			}
			api.Runs = installedAPI.Runs
			if !reflect.DeepEqual(api, installedAPI) {
				t.Errorf("expected only the runs changed:\n%+v\ngot:\n%+v", installedAPI, api)
			}
		})
	}
}

// An output is kept until the uninstall, or until a bundle that does not declare it
// is installed.
func TestRecordRunEndOutputs(t *testing.T) {
	ctx := t.Context()
	recordsStore := memory.New(nil)
	recorder := store.NewRecorder(newStore(recordsStore), nil, 10, time.Now)

	steps := []struct {
		name            string
		action          string
		bundle          string
		result          store.RunResult
		expectedOutputs []string
	}{
		{
			name:   "install",
			action: records.ActionInstall,
			bundle: `{"outputs":{"url":{},"key":{}}}`,
			result: store.RunResult{
				Status:  records.Succeeded,
				Outputs: map[string][]byte{"url": []byte("u"), "key": []byte("k")},
			},
			expectedOutputs: []string{"key", "url"},
		},
		{
			name:            "failed upgrade to a bundle without url",
			action:          records.ActionUpgrade,
			bundle:          `{"outputs":{"dsn":{},"key":{}}}`,
			result:          store.RunResult{Status: records.Failed},
			expectedOutputs: []string{"key", "url"},
		},
		{
			name:   "upgrade to a bundle without url",
			action: records.ActionUpgrade,
			bundle: `{"outputs":{"dsn":{},"key":{}}}`,
			result: store.RunResult{
				Status:  records.Succeeded,
				Outputs: map[string][]byte{"dsn": []byte("d")},
			},
			expectedOutputs: []string{"dsn", "key"},
		},
		{
			name:            "custom action",
			action:          "backup",
			bundle:          `{"outputs":{"dsn":{},"key":{}}}`,
			result:          store.RunResult{Status: records.Succeeded},
			expectedOutputs: []string{"dsn", "key"},
		},
		{
			name:            "failed uninstall",
			action:          records.ActionUninstall,
			bundle:          `{"outputs":{"dsn":{},"key":{}}}`,
			result:          store.RunResult{Status: records.Failed},
			expectedOutputs: []string{"dsn", "key"},
		},
		{
			name:   "uninstall",
			action: records.ActionUninstall,
			bundle: `{"outputs":{"dsn":{},"key":{}}}`,
			result: store.RunResult{
				Status:  records.Succeeded,
				Outputs: map[string][]byte{"key": []byte("k")},
			},
			expectedOutputs: nil,
		},
	}
	// The steps are the life of one installation: each starts from the previous one.
	for i, step := range steps {
		if err := recorder.RecordRunStart(ctx, "api", newPendingRun(fmt.Sprint(i), step.action), []byte(step.bundle)); err != nil {
			t.Fatal(err)
		}
		if _, err := recorder.RecordRunEnd(ctx, "api", step.result); err != nil {
			t.Fatal(err)
		}
		outputs := slices.Sorted(maps.Keys(loadInstallation(t, recordsStore, "api").Outputs))
		if !slices.Equal(outputs, step.expectedOutputs) {
			t.Errorf("%s: expected the outputs %v, got %v", step.name, step.expectedOutputs, outputs)
		}
	}
}

func TestRecordRunEndLostOutputs(t *testing.T) {
	tests := []struct {
		name            string
		action          string
		status          records.RunStatus
		message         string
		expectedStatus  records.RunStatus
		expectedMessage string
	}{
		{
			name:            "install",
			action:          records.ActionInstall,
			status:          records.Succeeded,
			expectedStatus:  records.Failed,
			expectedMessage: "outputs lost: a, b",
		},
		{
			name:            "failed install",
			action:          records.ActionInstall,
			status:          records.Failed,
			message:         "exit 1",
			expectedStatus:  records.Failed,
			expectedMessage: "exit 1; outputs lost: a, b",
		},
		{
			name:            "canceled install",
			action:          records.ActionInstall,
			status:          records.Canceled,
			message:         "interrupted",
			expectedStatus:  records.Canceled,
			expectedMessage: "interrupted; outputs lost: a, b",
		},
		{
			name:            "uninstall",
			action:          records.ActionUninstall,
			status:          records.Succeeded,
			expectedStatus:  records.Succeeded,
			expectedMessage: "outputs lost: a, b",
		},
		{
			name:            "failed uninstall",
			action:          records.ActionUninstall,
			status:          records.Failed,
			message:         "exit 1",
			expectedStatus:  records.Failed,
			expectedMessage: "exit 1; outputs lost: a, b",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			recorder := store.NewRecorder(newStore(memory.New(nil)), nil, 10, time.Now)
			if err := recorder.RecordRunStart(t.Context(), "api", newPendingRun("01", tc.action), []byte(`{}`)); err != nil {
				t.Fatal(err)
			}
			run, err := recorder.RecordRunEnd(t.Context(), "api", store.RunResult{
				Status:      tc.status,
				Message:     tc.message,
				LostOutputs: []string{"b", "a"},
			})
			if err != nil {
				t.Fatal(err)
			}
			if run.Status != tc.expectedStatus {
				t.Errorf("expected the status %s, got %s", tc.expectedStatus, run.Status)
			}
			if run.Message != tc.expectedMessage {
				t.Errorf("expected the message %q, got %q", tc.expectedMessage, run.Message)
			}
		})
	}
}

func TestRecordRunEndKeepsLastRuns(t *testing.T) {
	recordsStore := memory.New(nil)
	recorder := store.NewRecorder(newStore(recordsStore), nil, 3, time.Now)
	for i := range 5 {
		if err := recorder.RecordRunStart(t.Context(), "api", newPendingRun(fmt.Sprint(i), records.ActionUpgrade), []byte(`{}`)); err != nil {
			t.Fatal(err)
		}
		if _, err := recorder.RecordRunEnd(t.Context(), "api", store.RunResult{Status: records.Succeeded}); err != nil {
			t.Fatal(err)
		}
	}
	runIDs := []string{}
	for _, run := range loadInstallation(t, recordsStore, "api").Runs {
		runIDs = append(runIDs, run.ID)
	}
	if expected := []string{"2", "3", "4"}; !slices.Equal(runIDs, expected) {
		t.Errorf("expected the runs %v, got %v", expected, runIDs)
	}
}
