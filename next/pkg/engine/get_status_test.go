package engine

import (
	"bytes"
	"context"
	"errors"
	"io"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/orchestrator"
	"github.com/sntns/nemo/next/pkg/plugin"
	"github.com/sntns/nemo/next/pkg/records"
	"github.com/sntns/nemo/next/pkg/records/memory"
	"github.com/sntns/nemo/next/pkg/status"
)

const bucketYAML = `
  - name: bucket
    bundle:
      version: 1.0.0
`

const bucketCredentialYAML = `
    credentials:
      - name: token
        source:
          env: VENDOR_TOKEN
`

// newBucketDocument returns a bundle whose status needs a credential, with one action.
func newBucketDocument(t *testing.T, actionName string, isModifying bool) map[string]any {
	t.Helper()
	document := decodeBundleDocument(t, `{
		"definitions": {
			"text": {"type": "string"}
		},
		"credentials": {
			"token": {
				"env": "TOKEN",
				"required": true,
				"applyTo": ["install", "io.cnab.status", "status"]
			}
		},
		"actions": {}
	}`)
	if actionName != "" {
		document["actions"] = map[string]any{
			actionName: map[string]any{"modifies": isModifying},
		}
	}
	return document
}

// nemo does not know the services of a bundle that it did not build: it asks the bundle.
// CNAB calls that action io.cnab.status, Porter calls it status.
func TestGetStatusOfForeignBundle(t *testing.T) {
	tests := []struct {
		name              string
		actionName        string
		isModifyingAction bool
		// The bundle prints these lines and exits so, when its action runs.
		printedLines   []string
		actionExit     driver.Exit
		expectedRun    string
		expectedStatus *status.Result
	}{
		{
			name:       "action of CNAB",
			actionName: "io.cnab.status",
			actionExit: driver.Exit{Outputs: map[string][]byte{
				"status": []byte(`{"status":"Failed","message":"1 of 3 nodes is down"}`),
			}},
			expectedRun: "io.cnab.status bucket",
			expectedStatus: &status.Result{
				State: status.Failed,
				Report: status.Report{
					Status:  status.Failed,
					Message: "1 of 3 nodes is down",
				},
			},
		},
		{
			name:         "action of Porter that prints a text",
			actionName:   "status",
			printedLines: []string{"connecting", "3 nodes, all ready", ""},
			expectedRun:  "status bucket",
			expectedStatus: &status.Result{
				State:       status.Unknown,
				PrintedText: "connecting\n3 nodes, all ready",
			},
		},
		{
			name:         "text with a credential",
			actionName:   "status",
			printedLines: []string{"token s3cret is fine"},
			expectedRun:  "status bucket",
			expectedStatus: &status.Result{
				State:       status.Unknown,
				PrintedText: "token **** is fine",
			},
		},
		{
			name:       "action that fails",
			actionName: "status",
			actionExit: driver.Exit{
				Code:    3,
				Message: "no route to host",
			},
			expectedRun: "status bucket",
			expectedStatus: &status.Result{
				State:  status.Unknown,
				Reason: "status failed: no route to host",
			},
		},
		{
			name:              "action that modifies",
			actionName:        "status",
			isModifyingAction: true,
		},
		{
			name: "no action",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// Given an installed stack, with the bundle of another tool
			t.Setenv("VENDOR_TOKEN", "s3cret")
			world := newFakeWorld(t)
			pushForeignBundle(t, world, "bucket", "1.0.0", newBucketDocument(t, tc.actionName, tc.isModifyingAction))
			tokenOfAction := ""
			world.driver.RegisterProgram("registry.example.com/shop/bucket:1.0.0-installer", func(_ context.Context, operation driver.Operation, events event.Sink) driver.Exit {
				if operation.Action == "install" {
					return driver.Exit{}
				}
				tokenOfAction = operation.Environment["TOKEN"]
				for _, line := range tc.printedLines {
					events.Emit(event.Event{Kind: event.Log, Text: line})
				}
				return tc.actionExit
			})
			shop := Stack{
				Manifest:       decodeManifest(t, manifestWithoutAPI+bucketYAML+bucketCredentialYAML),
				RecordsBackend: memory.New(nil),
			}
			_, err := world.engine.Up(t.Context(), shop, UpOptions{})
			if err != nil {
				t.Fatal(err)
			}
			actionCount := len(world.listActions())
			serialBefore := loadStackRecords(t, world, shop).Serial

			// When its status is read
			report, err := world.engine.GetStatus(t.Context(), shop, StatusOptions{})
			if err != nil {
				t.Fatal(err)
			}

			// Then the bundle said it, with its credential
			bucket := report.Installations[0]
			if bucket.Name != "bucket" {
				t.Fatalf("expected bucket first, got %s", bucket.Name)
			}
			if !reflect.DeepEqual(bucket.Status, tc.expectedStatus) {
				t.Errorf("expected the status %+v, got %+v", tc.expectedStatus, bucket.Status)
			}
			var expectedActions []string
			if tc.expectedRun != "" {
				expectedActions = []string{tc.expectedRun}
				if tokenOfAction != "s3cret" {
					t.Errorf("expected its action to get the token, got %q", tokenOfAction)
				}
			}
			if got := world.listActions()[actionCount:]; !slices.Equal(got, expectedActions) {
				t.Errorf("expected %v, got %v", expectedActions, got)
			}
			if got := loadStackRecords(t, world, shop).Serial; got != serialBefore {
				t.Errorf("expected the records unchanged at serial %d, got %d", serialBefore, got)
			}

			// And the status of another installation does not ask it
			databaseReport, err := world.engine.GetStatus(t.Context(), shop, StatusOptions{Installations: []string{"database"}})
			if err != nil {
				t.Fatal(err)
			}
			if got := databaseReport.Installations[0].Status; got != nil {
				t.Errorf("expected no status for database, got %+v", got)
			}
			if got := world.listActions()[actionCount:]; !slices.Equal(got, expectedActions) {
				t.Errorf("expected nothing more run for database, got %v", got)
			}
		})
	}
}

// A bundle may print the value of one of its secret outputs.
func TestGetStatusMasksSecretOutput(t *testing.T) {
	world := newFakeWorld(t)
	pushForeignBundle(t, world, "bucket", "1.0.0", decodeBundleDocument(t, `{
		"definitions": {
			"secret": {"type": "string", "writeOnly": true}
		},
		"actions": {
			"status": {}
		},
		"outputs": {
			"password": {
				"definition": "secret",
				"path": "/cnab/app/outputs/password",
				"applyTo": ["install"]
			}
		}
	}`))
	world.driver.RegisterProgram("registry.example.com/shop/bucket:1.0.0-installer", func(_ context.Context, operation driver.Operation, events event.Sink) driver.Exit {
		if operation.Action == "install" {
			return driver.Exit{Outputs: map[string][]byte{"password": []byte("gen3rated")}}
		}
		events.Emit(event.Event{Kind: event.Log, Text: "the password is gen3rated"})
		return driver.Exit{}
	})
	shop := Stack{
		Manifest:       decodeManifest(t, manifestWithoutAPI+bucketYAML),
		RecordsBackend: memory.New(nil),
	}
	_, err := world.engine.Up(t.Context(), shop, UpOptions{})
	if err != nil {
		t.Fatal(err)
	}

	report, err := world.engine.GetStatus(t.Context(), shop, StatusOptions{})
	if err != nil {
		t.Fatal(err)
	}
	printedText := report.Installations[0].Status.PrintedText
	if !strings.HasPrefix(printedText, "the password is ") {
		t.Errorf("expected the text of the bundle, got %q", printedText)
	}
	if strings.Contains(printedText, "gen3rated") {
		t.Errorf("expected the password masked, got %q", printedText)
	}
}

// The manifest does not give the credential any more: the status of bucket says so, and
// the report has the other installation too.
func TestGetStatusWithoutCredential(t *testing.T) {
	t.Setenv("VENDOR_TOKEN", "s3cret")
	world := newFakeWorld(t)
	pushForeignBundle(t, world, "bucket", "1.0.0", newBucketDocument(t, "status", false))
	world.driver.RegisterProgram("registry.example.com/shop/bucket:1.0.0-installer", func(context.Context, driver.Operation, event.Sink) driver.Exit {
		return driver.Exit{}
	})
	shop := Stack{
		Manifest:       decodeManifest(t, manifestWithoutAPI+bucketYAML+bucketCredentialYAML),
		RecordsBackend: memory.New(nil),
	}
	_, err := world.engine.Up(t.Context(), shop, UpOptions{})
	if err != nil {
		t.Fatal(err)
	}

	shop.Manifest = decodeManifest(t, manifestWithoutAPI+bucketYAML)
	report, err := world.engine.GetStatus(t.Context(), shop, StatusOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Installations) != 2 {
		t.Fatalf("expected two installations, got %+v", report.Installations)
	}
	bucketStatus := report.Installations[0].Status
	if bucketStatus == nil {
		t.Fatal("expected a status for bucket, got none")
	}
	if !strings.Contains(bucketStatus.Reason, "token") {
		t.Errorf("expected a reason that names token, got %q", bucketStatus.Reason)
	}
	if got := world.listActions(); len(got) != 2 {
		t.Errorf("expected the two installs alone, got %v", got)
	}
}

func TestStatusRecordsAndStacksAfterRuns(t *testing.T) {
	databaseOutputs := map[string]map[string]string{
		"database": {"url": "postgres://shop_database:5432"},
	}
	tests := []struct {
		name                      string
		installExitCode           int
		isUninstallRun            bool
		uninstallExitCode         int
		expectedInstalled         bool
		expectedInstallationCount int
		expectedOutputs           map[string]map[string]string
	}{
		{
			name:                      "installed",
			expectedInstalled:         true,
			expectedInstallationCount: 1,
			expectedOutputs:           databaseOutputs,
		},
		{
			name:            "failed install",
			installExitCode: 1,
			expectedOutputs: databaseOutputs,
		},
		{
			name:            "uninstalled",
			isUninstallRun:  true,
			expectedOutputs: map[string]map[string]string{},
		},
		{
			name:                      "failed uninstall",
			isUninstallRun:            true,
			uninstallExitCode:         1,
			expectedInstalled:         true,
			expectedInstallationCount: 1,
			expectedOutputs:           databaseOutputs,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// Given an installer that succeeds or fails
			world := newFakeWorld(t)
			world.driver.RegisterProgram("registry.example.com/shop/database:16.2.0-installer", func(_ context.Context, operation driver.Operation, _ event.Sink) driver.Exit {
				switch operation.Action {
				case "install":
					return driver.Exit{
						Code:    tc.installExitCode,
						Outputs: map[string][]byte{"url": []byte("postgres://shop_database:5432")},
					}
				case "uninstall":
					return driver.Exit{Code: tc.uninstallExitCode}
				}
				return driver.Exit{Outputs: map[string][]byte{"status": []byte(`{"status":"Ready"}`)}}
			})
			shop := Stack{Manifest: decodeManifest(t, manifestWithoutAPI)}

			// When the stack is brought up, then maybe down
			_, err := world.engine.Up(t.Context(), shop, UpOptions{})
			isUpFailed := err != nil
			if isUpFailed != (tc.installExitCode != 0) {
				t.Fatalf("expected the up to fail with exit code %d only, got %v", tc.installExitCode, err)
			}
			if tc.isUninstallRun {
				_, err := world.engine.Down(t.Context(), shop, DownOptions{})
				isDownFailed := err != nil
				if isDownFailed != (tc.uninstallExitCode != 0) {
					t.Fatalf("expected the down to fail with exit code %d only, got %v", tc.uninstallExitCode, err)
				}
			}

			// Then the status, the outputs and the list of stacks agree
			report, err := world.engine.GetStatus(t.Context(), shop, StatusOptions{})
			if err != nil {
				t.Fatal(err)
			}
			if got := report.Installations[0].Installed; got != tc.expectedInstalled {
				t.Errorf("expected installed %t, got %t", tc.expectedInstalled, got)
			}
			outputs := loadStackRecords(t, world, shop).ListOutputs()
			if !maps.EqualFunc(outputs, tc.expectedOutputs, maps.Equal[map[string]string]) {
				t.Errorf("expected the outputs %v, got %v", tc.expectedOutputs, outputs)
			}
			stacks, err := world.engine.ListStacks(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if len(stacks) != 1 {
				t.Fatalf("expected one stack, got %+v", stacks)
			}
			if got := stacks[0].Installations; got != tc.expectedInstallationCount {
				t.Errorf("expected %d installations in the list of stacks, got %d", tc.expectedInstallationCount, got)
			}
		})
	}
}

// nopWriteCloser is a writer that has nothing to close.
type nopWriteCloser struct {
	io.Writer
}

func (nopWriteCloser) Close() error {
	return nil
}

// A read opens no driver: its settings may have a secret that a reader does not have.
func TestGetStatusAndLogsOpenNoDriver(t *testing.T) {
	// Given an installation whose upgrade was killed, and a driver that cannot be opened
	world := newKeeperWorld(t)
	shop := newKeeperStack(t, "1.0.0", memory.New(nil))
	_, err := world.engine.Up(t.Context(), shop, UpOptions{})
	if err != nil {
		t.Fatal(err)
	}
	recordKilledRun(t, world.fakeWorld, shop.RecordsBackend, "keeper", "1.0.0", "01KILLED", "upgrade")
	keeperService := orchestrator.Service{
		Installation: "keeper",
		Name:         "keeper",
	}
	world.target.AddService("shop", keeperService, "listening\n")
	world.engine.plugins.Drivers = driver.Factories{
		"docker": func(plugin.Config) (driver.Driver, error) {
			return nil, errors.New("a driver was opened")
		},
	}

	// Then the status is read
	report, err := world.engine.GetStatus(t.Context(), shop, StatusOptions{})
	if err != nil {
		t.Fatal(err)
	}
	lastRun := report.Installations[0].LastRun
	if lastRun.Status != records.Running {
		t.Errorf("expected the last run %s, got %s", records.Running, lastRun.Status)
	}
	if lastRun.Action != "upgrade" {
		t.Errorf("expected the last run to be an upgrade, got %s", lastRun.Action)
	}
	const expectedNote = "keeper: the last upgrade has no result yet"
	if !strings.Contains(report.Note, expectedNote) {
		t.Errorf("expected the note %q, got %q", expectedNote, report.Note)
	}

	// And the logs too
	var logs bytes.Buffer
	openWriter := func(string) io.WriteCloser {
		return nopWriteCloser{&logs}
	}
	err = world.engine.Logs(t.Context(), shop, nil, LogsOptions{}, openWriter)
	if err != nil {
		t.Errorf("expected the logs, got %v", err)
	}
	if got := logs.String(); got != "listening\n" {
		t.Errorf("expected the log %q, got %q", "listening\n", got)
	}
}
