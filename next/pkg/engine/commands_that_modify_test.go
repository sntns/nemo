package engine

// Up, Down and the two directions of Apply are written in full, each in its file. These
// tests run the same cases on the four, so that none loses a step that the others have.

import (
	"context"
	"errors"
	"testing"

	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/driver/drivertest"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/plan"
	"github.com/sntns/nemo/next/pkg/plugin"
	"github.com/sntns/nemo/next/pkg/records"
	"github.com/sntns/nemo/next/pkg/records/memory"
	"github.com/sntns/nemo/next/pkg/target"
)

// modifyingCommand is a command that takes the lock of a stack and runs its installers.
type modifyingCommand struct {
	name string
	// makePlan makes the plan that run applies. It is nil for a command that plans under
	// the lock.
	makePlan func(ctx context.Context, engine *Engine, stack Stack) (*plan.Plan, error)
	run      func(ctx context.Context, engine *Engine, stack Stack, reviewedPlan *plan.Plan) (*Result, error)
	// expectedAction is what it does to the database that is installed.
	expectedAction string
}

var modifyingCommands = []modifyingCommand{
	{
		name: "Up",
		run: func(ctx context.Context, engine *Engine, stack Stack, _ *plan.Plan) (*Result, error) {
			return engine.Up(ctx, stack, UpOptions{})
		},
		expectedAction: "upgrade database",
	},
	{
		name: "Apply an up plan",
		makePlan: func(ctx context.Context, engine *Engine, stack Stack) (*plan.Plan, error) {
			return engine.PlanUp(ctx, stack, UpOptions{})
		},
		run: func(ctx context.Context, engine *Engine, stack Stack, reviewedPlan *plan.Plan) (*Result, error) {
			return engine.Apply(ctx, stack, reviewedPlan, ApplyOptions{})
		},
		expectedAction: "upgrade database",
	},
	{
		name: "Down",
		run: func(ctx context.Context, engine *Engine, stack Stack, _ *plan.Plan) (*Result, error) {
			return engine.Down(ctx, stack, DownOptions{})
		},
		expectedAction: "uninstall database",
	},
	{
		name: "Apply a down plan",
		makePlan: func(ctx context.Context, engine *Engine, stack Stack) (*plan.Plan, error) {
			return engine.PlanDown(ctx, stack, DownOptions{})
		},
		run: func(ctx context.Context, engine *Engine, stack Stack, reviewedPlan *plan.Plan) (*Result, error) {
			return engine.Apply(ctx, stack, reviewedPlan, ApplyOptions{})
		},
		expectedAction: "uninstall database",
	},
}

// newInstalledDatabase returns a stack whose database is installed.
func newInstalledDatabase(t *testing.T, world *fakeWorld, recordsStore records.Store) Stack {
	t.Helper()
	stack := Stack{
		Manifest: decodeManifest(t, manifestWithoutAPI),
		Records:  recordsStore,
	}
	if _, err := world.engine.Up(t.Context(), stack, UpOptions{}); err != nil {
		t.Fatal(err)
	}
	return stack
}

// makeReviewedPlan returns the plan that the command applies, or nil if it takes none.
func makeReviewedPlan(t *testing.T, command modifyingCommand, world *fakeWorld, stack Stack) *plan.Plan {
	t.Helper()
	if command.makePlan == nil {
		return nil
	}
	reviewedPlan, err := command.makePlan(t.Context(), world.engine, stack)
	if err != nil {
		t.Fatal(err)
	}
	return reviewedPlan
}

// checkUnlocked checks that another command can take the lock.
func checkUnlocked(t *testing.T, recordsStore records.Store) {
	t.Helper()
	if _, err := recordsStore.Lock(t.Context(), records.LockInfo{ID: "01NEXT", Operation: "up"}); err != nil {
		t.Errorf("expected the lock released, got %v", err)
	}
}

func TestModifyingCommandOnInstalledStack(t *testing.T) {
	for _, command := range modifyingCommands {
		t.Run(command.name, func(t *testing.T) {
			world := newFakeWorld(t)
			recordsStore := memory.New(nil)
			stack := newInstalledDatabase(t, world, recordsStore)
			reviewedPlan := makeReviewedPlan(t, command, world, stack)
			actionCount := len(world.listActions())

			if _, err := command.run(t.Context(), world.engine, stack, reviewedPlan); err != nil {
				t.Fatal(err)
			}

			checkActions(t, world.listActions()[actionCount:], command.expectedAction)
			checkUnlocked(t, recordsStore)
		})
	}
}

func TestModifyingCommandOnLockedStack(t *testing.T) {
	for _, command := range modifyingCommands {
		t.Run(command.name, func(t *testing.T) {
			// Given a stack that another command has locked
			world := newFakeWorld(t)
			world.engine.lockTimeout = 0
			recordsStore := memory.New(nil)
			stack := newInstalledDatabase(t, world, recordsStore)
			reviewedPlan := makeReviewedPlan(t, command, world, stack)
			lockInfo := records.LockInfo{
				ID:        "01HOLDER",
				Operation: "up",
				Who:       "ana@mac",
			}
			if _, err := recordsStore.Lock(t.Context(), lockInfo); err != nil {
				t.Fatal(err)
			}
			actionCount := len(world.listActions())
			documentBefore := string(recordsStore.Document())

			// When the command runs
			_, err := command.run(t.Context(), world.engine, stack, reviewedPlan)

			// Then it does nothing, and says who has the lock
			if !errors.Is(err, errdefs.ErrLocked) {
				t.Errorf("expected error %v, got %v", errdefs.ErrLocked, err)
			}
			checkErrorContains(t, err, "ana@mac")
			checkActions(t, world.listActions()[actionCount:])
			if string(recordsStore.Document()) != documentBefore {
				t.Errorf("expected the records unchanged, got %s", recordsStore.Document())
			}

			// And the other command still has it
			if err := recordsStore.Unlock(t.Context(), "01HOLDER"); err != nil {
				t.Errorf("expected the lock still held, got %v", err)
			}
		})
	}
}

func TestModifyingCommandAfterKill(t *testing.T) {
	for _, command := range modifyingCommands {
		t.Run(command.name, func(t *testing.T) {
			// Given a database whose upgrade ended after its nemo was killed. Its records are
			// in the home: those that a caller saves keep the run objects one command more.
			world := newFakeWorld(t)
			stack := newInstalledDatabase(t, world, nil)
			recordsStore, _, err := world.engine.openRecords(stack)
			if err != nil {
				t.Fatal(err)
			}
			recordKilledRun(t, world, recordsStore, "database", "16.2.0", "01KILLED", "upgrade")
			addRunObject(world, "database", "01KILLED", "upgrade", driver.StateExited, driver.Exit{
				Outputs: map[string][]byte{"url": []byte("postgres://moved:5432")},
			})
			reviewedPlan := makeReviewedPlan(t, command, world, stack)

			// When the command runs its installer
			var killedRun records.Run
			var recordedURL string
			world.driver.RegisterProgram("registry.example.com/shop/database:16.2.0-installer", func(context.Context, driver.Operation, event.Sink) driver.Exit {
				killedRun = findRun(t, world, recordsStore, "database", "01KILLED")
				recordedURL = loadStackRecords(t, world, stack).ListOutputs()["database"]["url"]
				return driver.Exit{
					Outputs: map[string][]byte{"url": []byte("postgres://shop_database:5432")},
				}
			})
			actionCount := len(world.listActions())
			if _, err := command.run(t.Context(), world.engine, stack, reviewedPlan); err != nil {
				t.Fatal(err)
			}
			checkActions(t, world.listActions()[actionCount:], command.expectedAction)

			// Then the end of the killed run was already recorded, with its output
			if killedRun.Status != records.Succeeded {
				t.Errorf("expected the killed run recorded as succeeded, got %+v", killedRun)
			}
			if recordedURL != "postgres://moved:5432" {
				t.Errorf("expected the output of the killed run recorded, got %q", recordedURL)
			}

			// And its run object is removed
			runObjects, err := world.driver.List(t.Context(), "shop", testTargetID)
			if err != nil {
				t.Fatal(err)
			}
			if len(runObjects) != 0 {
				t.Errorf("expected no run object left, got %+v", runObjects)
			}
		})
	}
}

// Up and Down plan under the lock: a change before that is theirs to act on. Apply runs
// the plan that was reviewed, or nothing.
func TestModifyingCommandWhenTheRecordsChanged(t *testing.T) {
	for _, command := range modifyingCommands {
		t.Run(command.name, func(t *testing.T) {
			// Given a stack that another command upgraded since the plan was made
			world := newFakeWorld(t)
			recordsStore := memory.New(nil)
			stack := newInstalledDatabase(t, world, recordsStore)
			reviewedPlan := makeReviewedPlan(t, command, world, stack)
			if _, err := world.engine.Up(t.Context(), stack, UpOptions{}); err != nil {
				t.Fatal(err)
			}
			actionCount := len(world.listActions())

			// When the command runs
			_, err := command.run(t.Context(), world.engine, stack, reviewedPlan)

			// Then a reviewed plan is refused
			if command.makePlan == nil {
				if err != nil {
					t.Fatal(err)
				}
				checkActions(t, world.listActions()[actionCount:], command.expectedAction)
			} else {
				if !errors.Is(err, errdefs.ErrConflict) {
					t.Errorf("expected error %v, got %v", errdefs.ErrConflict, err)
				}
				checkErrorContains(t, err, "stack shop changed since the plan was made: the serial of the records is")
				checkActions(t, world.listActions()[actionCount:])
			}
			checkUnlocked(t, recordsStore)
		})
	}
}

func TestModifyingCommandWhenTheTargetChanged(t *testing.T) {
	for _, command := range modifyingCommands {
		t.Run(command.name, func(t *testing.T) {
			// Given a stack that is on two targets, and a plan for the first
			world := newFakeWorld(t)
			recordsStore := memory.New(nil)
			stack := newInstalledDatabase(t, world, recordsStore)
			otherTarget := replaceTarget(world, otherTargetID)
			if _, err := world.engine.Up(t.Context(), stack, UpOptions{}); err != nil {
				t.Fatal(err)
			}
			world.setTarget(world.target)
			reviewedPlan := makeReviewedPlan(t, command, world, stack)
			operationCount := len(world.driver.Operations())

			// When the command reaches the second
			world.setTarget(otherTarget)
			_, err := command.run(t.Context(), world.engine, stack, reviewedPlan)

			// Then a reviewed plan is refused
			if command.makePlan == nil {
				if err != nil {
					t.Fatal(err)
				}
				checkActions(t, world.listActionsByTarget(operationCount), command.expectedAction+" on another")
			} else {
				if !errors.Is(err, errdefs.ErrConflict) {
					t.Errorf("expected error %v, got %v", errdefs.ErrConflict, err)
				}
				checkErrorContains(t, err, "stack shop changed since the plan was made: the target is swarm another instead of swarm k2x9")
				checkActions(t, world.listActionsByTarget(operationCount))
			}
			checkUnlocked(t, recordsStore)
		})
	}
}

// fragileStore refuses to read the records while isGetFailing is true.
type fragileStore struct {
	*memory.Store
	isGetFailing bool
}

func (b *fragileStore) Get(ctx context.Context) ([]byte, error) {
	if b.isGetFailing {
		return nil, errors.New("the bucket does not answer")
	}
	return b.Store.Get(ctx)
}

// failingListDriver cannot list the run objects.
type failingListDriver struct {
	*drivertest.FakeDriver
}

func (failingListDriver) List(context.Context, string, target.Identity) ([]driver.RunObject, error) {
	return nil, errors.New("the daemon does not answer")
}

// A lock that stays after a failure would stop every next command.
func TestModifyingCommandReleasesTheLockOnFailure(t *testing.T) {
	tests := []struct {
		name          string
		breakStep     func(world *fakeWorld, recordsStore *fragileStore)
		expectedError string
	}{
		{
			name: "records that cannot be read",
			breakStep: func(_ *fakeWorld, recordsStore *fragileStore) {
				recordsStore.isGetFailing = true
			},
			expectedError: "the bucket does not answer",
		},
		{
			name: "run objects that cannot be listed",
			breakStep: func(world *fakeWorld, _ *fragileStore) {
				world.engine.plugins.Drivers = driver.Factories{
					"docker": func(plugin.Config) (driver.Driver, error) {
						return failingListDriver{world.driver}, nil
					},
				}
			},
			expectedError: "the daemon does not answer",
		},
		{
			name: "installer that fails",
			breakStep: func(world *fakeWorld, _ *fragileStore) {
				world.failInstallers("no space left on device")
			},
			expectedError: "no space left on device",
		},
	}
	for _, command := range modifyingCommands {
		for _, test := range tests {
			t.Run(command.name+", "+test.name, func(t *testing.T) {
				world := newFakeWorld(t)
				recordsStore := &fragileStore{Store: memory.New(nil)}
				stack := newInstalledDatabase(t, world, recordsStore)
				reviewedPlan := makeReviewedPlan(t, command, world, stack)
				test.breakStep(world, recordsStore)

				_, err := command.run(t.Context(), world.engine, stack, reviewedPlan)

				checkErrorContains(t, err, test.expectedError)
				checkUnlocked(t, recordsStore)
			})
		}
	}
}
