package engine

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/records"
	"github.com/sntns/nemo/next/pkg/records/memory"
)

// A command that waits for the lock says who has it, to the sink of the call.
func TestWaitForLockIsReported(t *testing.T) {
	tests := []struct {
		operation  string
		runCommand func(ctx context.Context, engine *Engine, shop Stack, events event.Sink) error
	}{
		{
			operation: "up",
			runCommand: func(ctx context.Context, engine *Engine, shop Stack, events event.Sink) error {
				_, err := engine.Up(ctx, shop, UpOptions{Events: events})
				return err
			},
		},
		{
			operation: "down",
			runCommand: func(ctx context.Context, engine *Engine, shop Stack, events event.Sink) error {
				_, err := engine.Down(ctx, shop, DownOptions{Events: events})
				return err
			},
		},
		{
			operation: "forget",
			runCommand: func(ctx context.Context, engine *Engine, shop Stack, events event.Sink) error {
				return engine.RemoveRecords(ctx, shop, RemoveRecordsOptions{Events: events})
			},
		},
		{
			operation: "move",
			runCommand: func(ctx context.Context, engine *Engine, shop Stack, events event.Sink) error {
				destination := Stack{
					Name:           "shop",
					RecordsBackend: memory.New(nil),
				}
				return engine.CopyRecords(ctx, shop, destination, CopyRecordsOptions{Events: events})
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.operation, func(t *testing.T) {
			// Given an installed stack, whose lock is taken
			world := newFakeWorld(t)
			world.engine.lockTimeout = 200 * time.Millisecond
			shop := Stack{Manifest: decodeManifest(t, shopManifest)}
			_, err := world.engine.Up(t.Context(), shop, UpOptions{})
			if err != nil {
				t.Fatal(err)
			}
			backend, _, err := world.engine.openRecords(shop)
			if err != nil {
				t.Fatal(err)
			}
			lockID, err := backend.Lock(t.Context(), records.LockInfo{
				ID:        "1",
				Who:       "ana@mac",
				Operation: "up",
			})
			if err != nil {
				t.Fatal(err)
			}

			// When a command waits for it
			callEvents := &event.Recorder{}
			err = tc.runCommand(t.Context(), world.engine, shop, callEvents)

			// Then it gives up, and has said for whom it waited
			if !errors.Is(err, errdefs.ErrLocked) {
				t.Errorf("expected ErrLocked, got %v", err)
			}
			waitIndex := slices.IndexFunc(callEvents.Events(), func(emittedEvent event.Event) bool {
				return emittedEvent.Kind == event.Step && emittedEvent.Action == "wait"
			})
			if waitIndex < 0 {
				t.Fatalf("expected a step wait, got %+v", callEvents.Events())
			}
			waitEvent := callEvents.Events()[waitIndex]
			if waitEvent.Status != event.Working {
				t.Errorf("expected the status %s, got %s", event.Working, waitEvent.Status)
			}
			if waitEvent.Stack != "shop" {
				t.Errorf("expected the stack shop, got %q", waitEvent.Stack)
			}
			if waitEvent.Operation != tc.operation {
				t.Errorf("expected the operation %s, got %s", tc.operation, waitEvent.Operation)
			}
			if !strings.Contains(waitEvent.Text, "ana@mac") {
				t.Errorf("expected a text that names ana@mac, got %q", waitEvent.Text)
			}
			err = backend.Unlock(t.Context(), lockID)
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

var (
	errReadOnlyBucket = errors.New("the bucket is read-only")
	errExpiredToken   = errors.New("the token has expired")
)

// expiredBackend is a backend whose credentials expire during the command: it does not
// confirm that a lock is released, and it removes nothing.
type expiredBackend struct {
	records.Backend
}

func (b expiredBackend) Unlock(ctx context.Context, lockID string) error {
	return errors.Join(b.Backend.Unlock(ctx, lockID), errExpiredToken)
}

func (b expiredBackend) Delete(context.Context) error {
	return errReadOnlyBucket
}

// A lock that is not released stops the next command.
func TestUnlockErrorOfCommands(t *testing.T) {
	const expectedError = "releasing the lock of the stack: the token has expired"
	world := newFakeWorld(t)
	backend := expiredBackend{memory.New(nil)}
	shop := Stack{
		Manifest:       decodeManifest(t, shopManifest),
		RecordsBackend: backend,
	}

	// It is the error of a command that did all it had to do.
	commands := []struct {
		name string
		run  func() (*Result, error)
	}{
		{
			name: "up",
			run: func() (*Result, error) {
				return world.engine.Up(t.Context(), shop, UpOptions{})
			},
		},
		{
			name: "apply",
			run: func() (*Result, error) {
				reviewedPlan, err := world.engine.PlanUp(t.Context(), shop, UpOptions{})
				if err != nil {
					return nil, err
				}
				return world.engine.Apply(t.Context(), shop, reviewedPlan, ApplyOptions{})
			},
		},
		{
			name: "down",
			run: func() (*Result, error) {
				return world.engine.Down(t.Context(), shop, DownOptions{})
			},
		},
	}
	for _, command := range commands {
		result, err := command.run()
		if err == nil || err.Error() != expectedError {
			t.Errorf("%s: expected the error %q, got %v", command.name, expectedError, err)
		}
		if result == nil {
			t.Errorf("%s: expected its result, got none", command.name)
			continue
		}
		if len(result.Nodes) == 0 {
			t.Errorf("%s: expected what it did, got no node", command.name)
		}
	}
	source := Stack{
		Name:           "shop",
		RecordsBackend: backend,
	}
	destination := Stack{
		Name:           "shop",
		RecordsBackend: memory.New(nil),
	}
	err := world.engine.CopyRecords(t.Context(), source, destination, CopyRecordsOptions{})
	if err == nil || err.Error() != expectedError {
		t.Errorf("move: expected the error %q, got %v", expectedError, err)
	}

	// It is a warning of a command that failed.
	const expectedWarning = "could not release the lock of the stack: the token has expired"
	err = world.engine.RemoveRecords(t.Context(), source, RemoveRecordsOptions{Force: true})
	if !errors.Is(err, errReadOnlyBucket) {
		t.Errorf("remove: expected the error of the backend, got %v", err)
	}
	hasWarning := slices.ContainsFunc(world.events.Events(), func(emittedEvent event.Event) bool {
		return emittedEvent.Kind == event.Warning && emittedEvent.Text == expectedWarning
	})
	if !hasWarning {
		t.Errorf("remove: expected the warning %q, got %+v", expectedWarning, world.events.Events())
	}
}

func TestUnlockInvalidStackName(t *testing.T) {
	world := newFakeWorld(t)
	err := world.engine.Unlock(t.Context(), Stack{Name: "../shop"}, "1")
	if !errors.Is(err, errdefs.ErrInvalid) {
		t.Fatalf("expected ErrInvalid, got %v", err)
	}
}

// remoteBackend is a backend across a network: it releases no lock for a context that
// is canceled.
type remoteBackend struct {
	records.Backend
}

func (b remoteBackend) Unlock(ctx context.Context, lockID string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return b.Backend.Unlock(ctx, lockID)
}

// Else the next command would wait for a nemo that is gone.
func TestInterruptedUpReleasesLock(t *testing.T) {
	world := newFakeWorld(t)
	world.engine.lockTimeout = 0
	ctx, interrupt := context.WithCancel(t.Context())
	defer interrupt()
	world.driver.RegisterProgram("registry.example.com/shop/database:16.2.0-installer", func(context.Context, driver.Operation, event.Sink) driver.Exit {
		interrupt()
		return driver.Exit{Code: 143}
	})
	shop := Stack{
		Manifest:       decodeManifest(t, shopManifest),
		RecordsBackend: remoteBackend{memory.New(nil)},
	}

	_, err := world.engine.Up(ctx, shop, UpOptions{})
	if err == nil {
		t.Fatal("expected the interrupted up to fail")
	}
	err = world.engine.RemoveRecords(t.Context(), shop, RemoveRecordsOptions{Force: true})
	if err != nil {
		t.Fatalf("expected the next command to take the lock, got %v", err)
	}
}

// lockRecorder is a backend that notes the operation of each lock.
type lockRecorder struct {
	records.Backend
	operations *[]string
}

func (r lockRecorder) Lock(ctx context.Context, lockInfo records.LockInfo) (string, error) {
	*r.operations = append(*r.operations, lockInfo.Operation)
	return r.Backend.Lock(ctx, lockInfo)
}

// Another command that waits prints the operation after "nemo ": it is a command that
// exists.
func TestLockOperation(t *testing.T) {
	world := newVaultWorld(t)
	var operations []string
	vault := world.newStack(t)
	vault.RecordsBackend = lockRecorder{
		Backend:    world.backend,
		operations: &operations,
	}
	otherPlace := Stack{
		Name: "shop",
		RecordsBackend: lockRecorder{
			Backend:    memory.New(nil),
			operations: &operations,
		},
	}
	commands := []struct {
		expectedOperations []string
		run                func() error
	}{
		{
			expectedOperations: []string{"up"},
			run: func() error {
				_, err := world.engine.Up(t.Context(), vault, UpOptions{})
				return err
			},
		},
		{
			expectedOperations: []string{"installation invoke"},
			run: func() error {
				_, err := world.engine.Invoke(t.Context(), vault, "vault", "seal", InvokeOptions{})
				return err
			},
		},
		{
			expectedOperations: []string{"stack import", "stack import"},
			run: func() error {
				return world.engine.CopyRecords(t.Context(), vault, otherPlace, CopyRecordsOptions{Operation: "stack import"})
			},
		},
		{
			expectedOperations: []string{"down"},
			run: func() error {
				_, err := world.engine.Down(t.Context(), vault, DownOptions{})
				return err
			},
		},
		{
			expectedOperations: []string{"stack rm"},
			run: func() error {
				return world.engine.RemoveRecords(t.Context(), vault, RemoveRecordsOptions{})
			},
		},
	}
	for _, command := range commands {
		t.Run(command.expectedOperations[0], func(t *testing.T) {
			operations = nil
			if err := command.run(); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(operations, command.expectedOperations) {
				t.Errorf("expected the locks of %v, got %v", command.expectedOperations, operations)
			}
		})
	}
}
