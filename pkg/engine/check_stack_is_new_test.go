package engine

import (
	"errors"
	"testing"

	"github.com/sntns/nemo/pkg/driver"
	"github.com/sntns/nemo/pkg/errdefs"
	"github.com/sntns/nemo/pkg/orchestrator"
	"github.com/sntns/nemo/pkg/records/memory"
)

// The check gives the answer of an up with CreateOnly, and changes nothing.
func TestCheckStackIsNew(t *testing.T) {
	up := func(t *testing.T, world *fakeWorld, stack Stack) {
		t.Helper()
		if _, err := world.engine.Up(t.Context(), stack, UpOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	tests := []struct {
		name string
		// prepare changes the target, and returns the records of the stack to check.
		prepare       func(t *testing.T, world *fakeWorld, stack Stack) *memory.Store
		expectedError string
	}{
		{
			name: "nothing",
			prepare: func(*testing.T, *fakeWorld, Stack) *memory.Store {
				return memory.New(nil)
			},
		},
		{
			name: "installed",
			prepare: func(t *testing.T, world *fakeWorld, stack Stack) *memory.Store {
				t.Helper()
				up(t, world, stack)
				return stack.Records.(*memory.Store)
			},
			expectedError: "shop: the stack already exists, with database",
		},
		{
			name: "installed, without its records",
			prepare: func(t *testing.T, world *fakeWorld, stack Stack) *memory.Store {
				t.Helper()
				up(t, world, stack)
				return memory.New(nil)
			},
			expectedError: "shop: the stack already exists, with database",
		},
		{
			name: "uninstalled, without its records",
			prepare: func(t *testing.T, world *fakeWorld, stack Stack) *memory.Store {
				t.Helper()
				up(t, world, stack)
				if _, err := world.engine.Down(t.Context(), stack, DownOptions{}); err != nil {
					t.Fatal(err)
				}
				return memory.New(nil)
			},
		},
		{
			name: "installer that runs",
			prepare: func(_ *testing.T, world *fakeWorld, _ Stack) *memory.Store {
				addRunObject(world, "api", "01RUNNING", "install", driver.StateRunning, driver.Exit{})
				return memory.New(nil)
			},
			expectedError: "shop: the stack already exists, with api",
		},
		{
			name: "services",
			prepare: func(_ *testing.T, world *fakeWorld, _ Stack) *memory.Store {
				world.target.AddService("shop", orchestrator.Service{Name: "postgres", Installation: "database"}, "")
				return memory.New(nil)
			},
			expectedError: "shop: the stack already exists, with database",
		},
		{
			name: "services of a former nemo",
			prepare: func(_ *testing.T, world *fakeWorld, _ Stack) *memory.Store {
				world.target.AddService("shop", orchestrator.Service{Name: "postgres"}, "")
				return memory.New(nil)
			},
			expectedError: "shop: the stack already exists, with postgres",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			world := newFakeWorld(t)
			stack := Stack{
				Manifest: decodeManifest(t, manifestWithoutAPI),
				Records:  memory.New(nil),
			}
			recordsStore := test.prepare(t, world, stack)
			actionCount := len(world.listActions())
			formerDocument := string(recordsStore.Document())

			// The manifest does not need its installations.
			checkedManifest := decodeManifest(t, manifestWithoutAPI)
			checkedManifest.Installations = nil
			err := world.engine.CheckStackIsNew(t.Context(), Stack{
				Manifest: checkedManifest,
				Records:  recordsStore,
			})

			if test.expectedError == "" && err != nil {
				t.Errorf("expected a new stack, got %v", err)
			}
			if test.expectedError != "" {
				if !errors.Is(err, errdefs.ErrAlreadyExists) {
					t.Errorf("expected error %v, got %v", errdefs.ErrAlreadyExists, err)
				}
				checkErrorContains(t, err, test.expectedError)
			}
			checkActions(t, world.listActions()[actionCount:])
			if document := string(recordsStore.Document()); document != formerDocument {
				t.Errorf("expected the same records, got %s", document)
			}
		})
	}
}
