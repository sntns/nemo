package engine

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/records"
	"github.com/sntns/nemo/next/pkg/records/memory"
)

// installShop installs the shop, and records it in a backend.
func installShop(t *testing.T, world *fakeWorld, backend *memory.Backend) {
	t.Helper()
	stack := Stack{
		Manifest:       decodeManifest(t, shopManifest),
		RecordsBackend: backend,
	}
	if _, err := world.engine.Up(t.Context(), stack, UpOptions{}); err != nil {
		t.Fatal(err)
	}
}

// nemo does not guess which records are the last ones.
func TestCopyRecords(t *testing.T) {
	tests := map[string]struct {
		isSourceEmpty        bool
		newDestination       func(t *testing.T, world *fakeWorld, sourceDocument []byte) *memory.Backend
		expectedToCopy       bool
		expectedError        error
		isDestinationChanged bool
	}{
		"empty destination": {
			newDestination: func(*testing.T, *fakeWorld, []byte) *memory.Backend {
				return memory.New(nil)
			},
			expectedToCopy:       true,
			isDestinationChanged: true,
		},
		"no records to move": {
			isSourceEmpty: true,
			newDestination: func(*testing.T, *fakeWorld, []byte) *memory.Backend {
				return memory.New(nil)
			},
		},
		"already copied": {
			newDestination: func(_ *testing.T, _ *fakeWorld, sourceDocument []byte) *memory.Backend {
				return memory.New(sourceDocument)
			},
		},
		"copy that was used since": {
			newDestination: func(t *testing.T, world *fakeWorld, sourceDocument []byte) *memory.Backend {
				backend := memory.New(sourceDocument)
				installShop(t, world, backend)
				return backend
			},
			expectedError: errdefs.ErrAlreadyExists,
		},
		"another stack of that name": {
			newDestination: func(t *testing.T, world *fakeWorld, _ []byte) *memory.Backend {
				backend := memory.New(nil)
				installShop(t, world, backend)
				return backend
			},
			expectedError: errdefs.ErrAlreadyExists,
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			world := newFakeWorld(t)
			source := memory.New(nil)
			if !test.isSourceEmpty {
				installShop(t, world, source)
			}
			sourceDocument := source.Document()
			destination := test.newDestination(t, world, source.Document())
			expectedDocument := destination.Document()
			if test.isDestinationChanged {
				expectedDocument = sourceDocument
			}
			sourceStack := Stack{Name: "shop", RecordsBackend: source}
			destinationStack := Stack{Name: "shop", RecordsBackend: destination}

			hasRecordsToCopy, err := world.engine.HasRecordsToCopy(t.Context(), sourceStack, destinationStack)
			if !errors.Is(err, test.expectedError) {
				t.Errorf("HasRecordsToCopy: expected error %v, got %v", test.expectedError, err)
			}
			if hasRecordsToCopy != test.expectedToCopy {
				t.Errorf("HasRecordsToCopy: expected %t, got %t", test.expectedToCopy, hasRecordsToCopy)
			}

			err = world.engine.CopyRecords(t.Context(), sourceStack, destinationStack, CopyRecordsOptions{})
			if !errors.Is(err, test.expectedError) {
				t.Errorf("CopyRecords: expected error %v, got %v", test.expectedError, err)
			}
			if !bytes.Equal(destination.Document(), expectedDocument) {
				t.Errorf("CopyRecords: expected the destination %s, got %s", expectedDocument, destination.Document())
			}
			if !bytes.Equal(source.Document(), sourceDocument) {
				t.Errorf("CopyRecords: expected the source unchanged, got %s", source.Document())
			}

			// Once they are moved, there is nothing to move
			if test.expectedToCopy {
				hasRecordsAgain, err := world.engine.HasRecordsToCopy(t.Context(), sourceStack, destinationStack)
				if err != nil {
					t.Error(err)
				}
				if hasRecordsAgain {
					t.Error("HasRecordsToCopy after the copy: expected false, got true")
				}
			}
		})
	}
}

func TestHasRecordsToCopyOfAnotherStack(t *testing.T) {
	world := newFakeWorld(t)
	shopStack := Stack{Name: "shop", RecordsBackend: memory.New(nil)}
	blogStack := Stack{Name: "blog", RecordsBackend: memory.New(nil)}

	_, err := world.engine.HasRecordsToCopy(t.Context(), shopStack, blogStack)

	if !errors.Is(err, errdefs.ErrInvalid) {
		t.Errorf("expected error %v, got %v", errdefs.ErrInvalid, err)
	}
}

// The first move may have been killed between its copy and its removal of the source.
func TestCopyRecordsRemoveSource(t *testing.T) {
	tests := map[string]struct {
		newDestination   func(t *testing.T, world *fakeWorld, sourceDocument []byte) *memory.Backend
		expectedError    error
		isSourceExpected bool
	}{
		"empty destination": {
			newDestination: func(*testing.T, *fakeWorld, []byte) *memory.Backend {
				return memory.New(nil)
			},
		},
		"already copied": {
			newDestination: func(_ *testing.T, _ *fakeWorld, sourceDocument []byte) *memory.Backend {
				return memory.New(sourceDocument)
			},
		},
		"other records in the destination": {
			newDestination: func(t *testing.T, world *fakeWorld, _ []byte) *memory.Backend {
				backend := memory.New(nil)
				installShop(t, world, backend)
				return backend
			},
			expectedError:    errdefs.ErrAlreadyExists,
			isSourceExpected: true,
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			world := newFakeWorld(t)
			source := memory.New(nil)
			installShop(t, world, source)
			sourceDocument := source.Document()
			destination := test.newDestination(t, world, source.Document())
			sourceStack := Stack{Name: "shop", RecordsBackend: source}
			destinationStack := Stack{Name: "shop", RecordsBackend: destination}

			err := world.engine.CopyRecords(t.Context(), sourceStack, destinationStack, CopyRecordsOptions{RemoveSource: true})
			if !errors.Is(err, test.expectedError) {
				t.Fatalf("expected error %v, got %v", test.expectedError, err)
			}

			hasSource := source.Document() != nil
			if hasSource != test.isSourceExpected {
				t.Errorf("expected records in the source: %t, got %s", test.isSourceExpected, source.Document())
			}
			if test.expectedError == nil && !bytes.Equal(destination.Document(), sourceDocument) {
				t.Errorf("expected the destination %s, got %s", sourceDocument, destination.Document())
			}
		})
	}
}

// busyBackend is locked by another command, which writes the records before nemo gets
// the lock.
type busyBackend struct {
	*memory.Backend
	runOtherCommand func()
}

func (b busyBackend) Lock(ctx context.Context, lockInfo records.LockInfo) (string, error) {
	b.runOtherCommand()
	return b.Backend.Lock(ctx, lockInfo)
}

func TestCopyRecordsLockedDestination(t *testing.T) {
	world := newFakeWorld(t)
	world.engine.lockTimeout = 0
	source := memory.New(nil)
	installShop(t, world, source)
	destination := memory.New(nil)
	lockInfo := records.LockInfo{
		ID:        "1",
		Who:       "ana@mac",
		Operation: "up",
	}
	if _, err := destination.Lock(t.Context(), lockInfo); err != nil {
		t.Fatal(err)
	}

	err := world.engine.CopyRecords(t.Context(), Stack{Name: "shop", RecordsBackend: source}, Stack{Name: "shop", RecordsBackend: destination}, CopyRecordsOptions{})

	if !errors.Is(err, errdefs.ErrLocked) {
		t.Errorf("expected error %v, got %v", errdefs.ErrLocked, err)
	}
	if destination.Document() != nil {
		t.Errorf("expected the destination empty, got %s", destination.Document())
	}
}

// An up that runs while the move waits for the lock is not lost.
func TestCopyRecordsAfterAnUpInTheDestination(t *testing.T) {
	world := newFakeWorld(t)
	source := memory.New(nil)
	installShop(t, world, source)
	destination := memory.New(nil)
	var upDocument []byte
	busyDestination := busyBackend{
		Backend: destination,
		runOtherCommand: func() {
			installShop(t, world, destination)
			upDocument = destination.Document()
		},
	}

	err := world.engine.CopyRecords(t.Context(), Stack{Name: "shop", RecordsBackend: source}, Stack{Name: "shop", RecordsBackend: busyDestination}, CopyRecordsOptions{})

	if !errors.Is(err, errdefs.ErrAlreadyExists) {
		t.Errorf("expected error %v, got %v", errdefs.ErrAlreadyExists, err)
	}
	if !bytes.Equal(destination.Document(), upDocument) {
		t.Errorf("expected the records of the up, got %s", destination.Document())
	}
}

func TestCopyRecordsTwiceAtOnce(t *testing.T) {
	// Given a move that ends while a second one waits for the lock
	world := newFakeWorld(t)
	source := memory.New(nil)
	installShop(t, world, source)
	sourceStack := Stack{Name: "shop", RecordsBackend: source}
	destinationStack := Stack{Name: "shop", RecordsBackend: memory.New(nil)}
	busySource := busyBackend{
		Backend: source,
		runOtherCommand: func() {
			if err := world.engine.CopyRecords(t.Context(), sourceStack, destinationStack, CopyRecordsOptions{}); err != nil {
				t.Fatal(err)
			}
		},
	}

	// When the second one gets the lock, then it has nothing to do
	err := world.engine.CopyRecords(t.Context(), Stack{Name: "shop", RecordsBackend: busySource}, destinationStack, CopyRecordsOptions{})
	if err != nil {
		t.Errorf("expected nothing to move, got %v", err)
	}
	hasRecordsToCopy, err := world.engine.HasRecordsToCopy(t.Context(), sourceStack, destinationStack)
	if err != nil {
		t.Error(err)
	}
	if hasRecordsToCopy {
		t.Error("HasRecordsToCopy after both copies: expected false, got true")
	}
}
