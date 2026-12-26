package engine

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/plan"
	"github.com/sntns/nemo/next/pkg/records"
	"github.com/sntns/nemo/next/pkg/records/memory"
)

// A plan changes nothing, and does not wait, even if a command was killed and another
// one has the lock.
func TestPlanChangesNothing(t *testing.T) {
	tests := []struct {
		name     string
		makePlan func(ctx context.Context, engine *Engine, shop Stack) (*plan.Plan, error)
	}{
		{
			name: "up",
			makePlan: func(ctx context.Context, engine *Engine, shop Stack) (*plan.Plan, error) {
				return engine.PlanUp(ctx, shop, UpOptions{})
			},
		},
		{
			name: "down",
			makePlan: func(ctx context.Context, engine *Engine, shop Stack) (*plan.Plan, error) {
				return engine.PlanDown(ctx, shop, DownOptions{})
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// Given an installed stack, with the runs of killed commands, whose lock is taken
			world := newFakeWorld(t)
			world.engine.lockTimeout = 0
			backend := memory.New(nil)
			shop := Stack{
				Manifest:       decodeManifest(t, shopManifest),
				RecordsBackend: backend,
			}
			_, err := world.engine.Up(t.Context(), shop, UpOptions{})
			if err != nil {
				t.Fatal(err)
			}
			recordKilledRun(t, world, backend, "api", "1.4.0", "01KILLED", "upgrade")
			addRunObject(world, "api", "01KILLED", "upgrade", driver.StateExited, driver.Exit{})
			addRunObject(world, "database", "01OTHERS", "upgrade", driver.StateExited, driver.Exit{})
			_, err = backend.Lock(t.Context(), records.LockInfo{
				ID:        "1",
				Who:       "ana@mac",
				Operation: "up",
			})
			if err != nil {
				t.Fatal(err)
			}
			documentBefore := backend.Document()
			callCount := len(world.target.Calls())

			// When a plan is made
			_, err = tc.makePlan(t.Context(), world.engine, shop)

			// Then it does not wait, and it writes nothing
			if err != nil {
				t.Fatalf("expected a plan while another command has the lock, got %v", err)
			}
			if got := backend.Document(); !bytes.Equal(got, documentBefore) {
				t.Errorf("expected the records %s, got %s", documentBefore, got)
			}
			if got := world.target.Calls()[callCount:]; len(got) > 0 {
				t.Errorf("expected the target unchanged, got %v", got)
			}
			hasWaited := slices.ContainsFunc(world.events.Events(), func(emittedEvent event.Event) bool {
				return emittedEvent.Operation == "plan" && emittedEvent.Action == "wait"
			})
			if hasWaited {
				t.Error("expected the plan not to wait")
			}
		})
	}
}

// Else the installations that were not asked would be planned as unchanged.
func TestPlanUpInterruptedDuringStatus(t *testing.T) {
	world := newFakeWorld(t)
	shop := Stack{
		Manifest:       decodeManifest(t, shopManifest),
		RecordsBackend: memory.New(nil),
	}
	_, err := world.engine.Up(t.Context(), shop, UpOptions{})
	if err != nil {
		t.Fatal(err)
	}
	ctx, interrupt := context.WithCancel(t.Context())
	defer interrupt()
	world.driver.RegisterProgram("registry.example.com/shop/database:16.2.0-installer", func(context.Context, driver.Operation, event.Sink) driver.Exit {
		interrupt()
		return driver.Exit{Code: 143}
	})

	upPlan, err := world.engine.PlanUp(ctx, shop, UpOptions{
		Policy:        plan.PolicyOnChange,
		CheckStatuses: true,
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v and the plan %v", err, upPlan)
	}
}

func TestUpInvalidRequest(t *testing.T) {
	manifestWithTLS := strings.Replace(shopManifest, "  orchestrator: swarm\n", `
  orchestrator: swarm
  host: tcp://10.0.0.1:2376
  tls:
    ca:
      path: ca.pem
`, 1)

	tests := []struct {
		name string
		// manifestYAML is shopManifest if it is empty.
		manifestYAML    string
		stackName       string
		options         UpOptions
		expectedMessage string
	}{
		{
			name:            "unknown policy",
			options:         UpOptions{Policy: "sometimes"},
			expectedMessage: `policy "sometimes"`,
		},
		{
			name:            "installation named twice",
			options:         UpOptions{Installations: []string{"api", "api"}},
			expectedMessage: "installation api is given twice",
		},
		{
			name:            "invalid installation name",
			options:         UpOptions{Installations: []string{"../api"}},
			expectedMessage: "../api",
		},
		{
			name:            "invalid installation name to recreate",
			options:         UpOptions{ForceRecreate: []string{"../api"}},
			expectedMessage: "../api",
		},
		{
			name:            "installation to recreate named twice",
			options:         UpOptions{ForceRecreate: []string{"api", "api"}},
			expectedMessage: "installation api is given twice",
		},
		{
			name:            "statuses without on-change",
			options:         UpOptions{CheckStatuses: true},
			expectedMessage: "statuses can only be checked with the policy on-change",
		},
		{
			name:            "manifest of another stack",
			stackName:       "blog",
			expectedMessage: "stack name blog is not the one of the manifest, shop",
		},
		{
			name:            "unknown source of a parameter",
			manifestYAML:    newManifestWithLogLevel("{command: whoami}"),
			expectedMessage: "api: parameter log-level: source command: this version of nemo only supports env",
		},
		{
			name:            "unknown source of a certificate",
			manifestYAML:    manifestWithTLS,
			expectedMessage: "target.tls.ca: source path: this version of nemo only supports env",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			world := newFakeWorld(t)
			world.engine.plugins.ValueStore = newConstantSources("info")
			manifestYAML := shopManifest
			if tc.manifestYAML != "" {
				manifestYAML = tc.manifestYAML
			}
			stack := Stack{
				Name:           tc.stackName,
				Manifest:       decodeManifest(t, manifestYAML),
				RecordsBackend: memory.New(nil),
			}

			_, err := world.engine.Up(t.Context(), stack, tc.options)
			if !errors.Is(err, errdefs.ErrInvalid) {
				t.Fatalf("expected ErrInvalid, got %v", err)
			}
			if !strings.Contains(err.Error(), tc.expectedMessage) {
				t.Errorf("expected the message %q, got %v", tc.expectedMessage, err)
			}
			if got := world.listActions(); len(got) > 0 {
				t.Errorf("expected no installer run, got %v", got)
			}
		})
	}
}
