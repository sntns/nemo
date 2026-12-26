package statuses_test

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/sntns/nemo/next/internal/bus"
	"github.com/sntns/nemo/next/internal/inputs"
	"github.com/sntns/nemo/next/internal/load"
	"github.com/sntns/nemo/next/internal/operation"
	"github.com/sntns/nemo/next/internal/runner"
	"github.com/sntns/nemo/next/internal/statuses"
	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/driver/drivertest"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/manifest"
	"github.com/sntns/nemo/next/pkg/records"
	"github.com/sntns/nemo/next/pkg/source"
	"github.com/sntns/nemo/next/pkg/status"
	"github.com/sntns/nemo/next/pkg/target"
)

const (
	installerImage = "registry.example.com/shop/api:1.4.0-installer"
	apiBundleJSON  = `{"schemaVersion": "1.2.0", "name": "api", "version": "1.4.0",
		"invocationImages": [{"imageType": "docker", "image": "` + installerImage + `"}],
		"actions": {"io.cnab.status": {}},
		"definitions": {"text": {"type": "string"}, "cache": {"type": "string", "pattern": "^redis:"}},
		"parameters": {
			"db-url": {"definition": "text", "destination": {"env": "DB_URL"}, "required": true},
			"cache-url": {"definition": "cache", "destination": {"env": "CACHE_URL"}}},
		"credentials": {"token": {"env": "TOKEN", "required": true}},
		"custom": {
			"io.cnab.dependencies": {"requires": {"db": {"bundle": "registry.example.com/shop/database"}}},
			"io.cnab.parameter-sources": {
				"db-url": {"priority": ["dependencies.output"], "sources": {"dependencies.output": {"dependency": "db", "name": "url"}}},
				"cache-url": {"priority": ["dependencies.output"], "sources": {"dependencies.output": {"dependency": "db", "name": "cache"}}}}}}`
)

var targetIdentity = target.Identity{Kind: "swarm", ID: "k2x9"}

// fixture is the stack shop. The status action of its api is given a token of the
// manifest, and the url that the database gave.
type fixture struct {
	fakeDriver   *drivertest.FakeDriver
	reader       statuses.Reader
	stackRecords *records.StackRecords
}

func newFixture(behaviour drivertest.Program) *fixture {
	fakeDriver := drivertest.NewFakeDriver()
	fakeDriver.RegisterProgram(drivertest.SucceedImage, behaviour)

	stackManifest := &manifest.Manifest{
		Name: "shop",
		Installations: []manifest.Installation{
			{
				Name: "database",
			},
			{
				Name: "api",
				Credentials: []manifest.Credential{
					{Name: "token", Source: manifest.Source{Key: "env", Value: "TOKEN"}},
				},
			},
		},
	}
	databaseURL := records.Value("postgres://db")
	stackRecords := &records.StackRecords{
		Installations: map[string]*records.Installation{
			"database": {
				Outputs: map[string]records.Output{"url": {Value: &databaseURL}},
			},
			"api": {
				Dependencies: map[string]string{"db": "database"},
			},
		},
	}

	eventBus := bus.New(event.Discard, "shop", "status", time.Now)
	var runCount atomic.Int32
	return &fixture{
		fakeDriver:   fakeDriver,
		stackRecords: stackRecords,
		reader: statuses.Reader{
			InputResolver: inputs.Resolver{
				Manifest: stackManifest,
				Sources: source.Func(func(_, _ string) (string, error) {
					return "t0k3n", nil
				}),
			},
			OperationBuilder: operation.Builder{
				Manifest: stackManifest,
				TargetID: targetIdentity,
				Events:   eventBus,
				NewRunID: func() string {
					return fmt.Sprintf("01RUN%d", runCount.Add(1))
				},
				Access: func() (target.Access, error) {
					return target.Access{}, nil
				},
			},
			Runner: runner.Runner{Driver: fakeDriver, Events: eventBus},
			Events: eventBus,
		},
	}
}

// readStatuses reads the statuses of these installations, whose bundle has its
// installer at this address.
func (f *fixture) readStatuses(t *testing.T, relocatedImage string, installationNames ...string) map[string]status.Result {
	t.Helper()
	bundle, err := load.DecodeBundle("docker://registry.example.com/shop/api:1.4.0", "registry.example.com/shop/api", "sha256:aa", []byte(apiBundleJSON))
	if err != nil {
		t.Fatal(err)
	}
	bundle.Images = map[string]string{installerImage: relocatedImage}
	bundles := map[string]load.RenderedBundle{}
	for _, installationName := range installationNames {
		bundles[installationName] = load.RenderedBundle{Bundle: bundle}
	}
	statusesByInstallation, err := f.reader.ReadStatuses(t.Context(), f.stackRecords, installationNames, bundles)
	if err != nil {
		t.Fatal(err)
	}
	return statusesByInstallation
}

// writeStatus returns the behaviour of an installer that writes this status.
func writeStatus(statusOutput string) drivertest.Program {
	return func(context.Context, driver.Operation, event.Sink) driver.Exit {
		return driver.Exit{
			Outputs: map[string][]byte{status.Output: []byte(statusOutput)},
		}
	}
}

// A status is the one that the bundle gives, or else unknown, with the reason. The
// action never runs without an input that it requires.
func TestReadStatuses(t *testing.T) {
	tests := []struct {
		name      string
		change    func(f *fixture)
		behaviour drivertest.Program
		// installerAddress is drivertest.SucceedImage if it is empty.
		installerAddress string
		expectedRunCount int
		expectedStatus   string
	}{
		{
			name:             "a status",
			behaviour:        writeStatus(`{"status": "Ready"}`),
			expectedRunCount: 1,
			expectedStatus:   "Ready",
		},
		{
			name:             "a message with a secret",
			behaviour:        writeStatus(`{"status": "Failed", "message": "refused t0k3n"}`),
			expectedRunCount: 1,
			expectedStatus:   "Failed: refused ***",
		},
		{
			name:             "an output that is no status",
			behaviour:        writeStatus(`up`),
			expectedRunCount: 1,
			expectedStatus:   "unknown: status output: ",
		},
		{
			name: "an action that writes a status and fails",
			behaviour: func(context.Context, driver.Operation, event.Sink) driver.Exit {
				return driver.Exit{
					Code:    1,
					Message: "no route",
					Outputs: map[string][]byte{status.Output: []byte(`{"status": "Ready"}`)},
				}
			},
			expectedRunCount: 1,
			expectedStatus:   "unknown: io.cnab.status failed: no route",
		},
		{
			name:             "an installer that cannot start",
			installerAddress: drivertest.MissingImage,
			expectedStatus:   "unknown: io.cnab.status: the installer could not start: ",
		},
		{
			name: "a credential that the manifest gives no more",
			change: func(f *fixture) {
				f.reader.InputResolver.Manifest.Installations[1].Credentials = nil
			},
			expectedStatus: "unknown: required credentials were not provided: token",
		},
		{
			name: "an output that is recorded no more",
			change: func(f *fixture) {
				f.stackRecords.Installations["database"].Outputs = nil
			},
			expectedStatus: "unknown: parameter db-url takes an output of database, but this output is not in the records",
		},
		{
			name: "an output that is not valid",
			change: func(f *fixture) {
				outputs := f.stackRecords.Installations["database"].Outputs
				outputs["cache"] = outputs["url"]
			},
			expectedStatus: "unknown: parameter cache-url takes an output of database, which is not valid: value does not match the definition of the parameter",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(tc.behaviour)
			if tc.change != nil {
				tc.change(f)
			}
			installerAddress := tc.installerAddress
			if installerAddress == "" {
				installerAddress = drivertest.SucceedImage
			}

			installationStatus := f.readStatuses(t, installerAddress, "api")["api"]

			if !strings.HasPrefix(installationStatus.String(), tc.expectedStatus) {
				t.Errorf("expected the status %q, got %q", tc.expectedStatus, installationStatus)
			}
			runCount := len(f.fakeDriver.Operations())
			if runCount != tc.expectedRunCount {
				t.Errorf("expected %d runs, got %d", tc.expectedRunCount, runCount)
			}
			runObjects, err := f.fakeDriver.List(t.Context(), "shop", targetIdentity)
			if err != nil {
				t.Fatal(err)
			}
			if len(runObjects) > 0 {
				t.Errorf("expected no run object left, got %v", runObjects)
			}
		})
	}
}

// The status actions share the slots of the other installers of a command.
func TestReadStatusesTakesSlots(t *testing.T) {
	const slotCount = 2
	const installationCount = 8
	var runningCount atomic.Int32
	var maxRunningCount atomic.Int32
	f := newFixture(func(context.Context, driver.Operation, event.Sink) driver.Exit {
		defer runningCount.Add(-1)
		currentCount := runningCount.Add(1)
		if currentCount > maxRunningCount.Load() {
			maxRunningCount.Store(currentCount)
		}
		time.Sleep(5 * time.Millisecond)
		return driver.Exit{
			Outputs: map[string][]byte{status.Output: []byte(`{"status": "Ready"}`)},
		}
	})
	f.reader.Runner.Slots = make(chan struct{}, slotCount)

	stackManifest := f.reader.InputResolver.Manifest
	apiCredentials := stackManifest.Installations[1].Credentials
	var installationNames []string
	for i := range installationCount {
		installationName := fmt.Sprintf("api%d", i)
		installationNames = append(installationNames, installationName)
		f.stackRecords.Installations[installationName] = f.stackRecords.Installations["api"]
		stackManifest.Installations = append(stackManifest.Installations, manifest.Installation{
			Name:        installationName,
			Credentials: apiCredentials,
		})
	}

	statusesByInstallation := f.readStatuses(t, drivertest.SucceedImage, installationNames...)

	if len(statusesByInstallation) != installationCount {
		t.Fatalf("expected %d statuses, got %v", installationCount, statusesByInstallation)
	}
	for _, installationName := range installationNames {
		if statusesByInstallation[installationName].State != status.Ready {
			t.Errorf("expected %s to be ready, got %v", installationName, statusesByInstallation[installationName])
		}
	}
	if maxRunningCount.Load() > slotCount {
		t.Errorf("expected at most %d runs at once, got %d", slotCount, maxRunningCount.Load())
	}
}

// The deadline of a status is not in the manifest: the message does not name a setting
// that would change nothing.
func TestReadStatusDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stack := newFixture(func(ctx context.Context, _ driver.Operation, _ event.Sink) driver.Exit {
			<-ctx.Done()
			return driver.Exit{Code: 143}
		})
		stack.reader.Runner.DeadlineSetting = "installer.deadline"

		result := stack.readStatuses(t, drivertest.SucceedImage, "api")["api"]

		const expectedReason = "io.cnab.status failed: the installer was stopped because it ran for more than 1m0s: the installer exited with code 143"
		if result.Reason != expectedReason {
			t.Errorf("expected the reason %q, got %q", expectedReason, result.Reason)
		}
	})
}
