// Package drivertest has the test suite that every driver must pass, and a
// driver in memory for the tests of the engine. In this fake driver, each
// invocation image is a Go function.
package drivertest

import (
	"context"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/plugin"
	"github.com/sntns/nemo/next/pkg/target"
)

// Images that every fake knows, and that the suite runs.
const (
	SucceedImage = "fake/succeed"
	FailImage    = "fake/fail"
	SleepImage   = "fake/sleep"
	// MissingImage is an image that does not exist.
	MissingImage = "fake/missing"
)

// Program is what an invocation image does. FakeDriver ends ctx to stop it,
// and it must then return.
type Program func(ctx context.Context, operation driver.Operation, events event.Sink) driver.Exit

var _ driver.Driver = (*FakeDriver)(nil)

// FakeDriver is a driver whose run objects are in memory. They have the same
// names as in the real drivers.
type FakeDriver struct {
	mu         sync.Mutex
	programs   map[string]Program
	runs       map[string]*fakeRun
	operations []driver.Operation
	deployFunc func(operation driver.Operation)
}

// fakeRun is a run object, with the exit and the log that a target would keep.
type fakeRun struct {
	object driver.RunObject
	exit   driver.Exit
	log    *fakeLog
	// stop asks the installer to end. ended is closed once it has.
	stop  func()
	ended chan struct{}
}

// NewFakeDriver returns a driver that knows the images of this package.
func NewFakeDriver() *FakeDriver {
	return &FakeDriver{
		programs: map[string]Program{
			SucceedImage: func(_ context.Context, operation driver.Operation, events event.Sink) driver.Exit {
				events.Emit(event.Event{Kind: event.Log, Text: "installing " + operation.Installation})
				return driver.Exit{
					Outputs: map[string][]byte{"url": []byte("postgres://db")},
				}
			},
			FailImage: func(context.Context, driver.Operation, event.Sink) driver.Exit {
				return driver.Exit{
					Code:    1,
					Message: "exit 1",
					Outputs: map[string][]byte{"partial": []byte("half")},
				}
			},
			SleepImage: func(ctx context.Context, _ driver.Operation, events event.Sink) driver.Exit {
				events.Emit(event.Event{Kind: event.Log, Text: "waiting"})
				<-ctx.Done()
				time.Sleep(StopDuration)
				events.Emit(event.Event{Kind: event.Log, Text: "stopped"})
				return driver.Exit{
					Code:    143,
					Message: "stopped",
					Outputs: map[string][]byte{"partial": []byte("half")},
				}
			},
		},
		runs: map[string]*fakeRun{},
	}
}

// Open returns this fake.
func (f *FakeDriver) Open(plugin.Config) (driver.Driver, error) {
	return f, nil
}

// RegisterProgram sets what an invocation image does, at any digest. If the program
// is nil, the image does not exist.
func (f *FakeDriver) RegisterProgram(image string, program Program) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.programs[image] = program
}

// SetDeployFunc sets a function to call after each successful run that
// modifies. It changes the target as a real installer would.
func (f *FakeDriver) SetDeployFunc(deployFunc func(operation driver.Operation)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deployFunc = deployFunc
}

// Operations returns the operations that were started, in order.
func (f *FakeDriver) Operations() []driver.Operation {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.operations)
}

// AddRunObject adds a run object, as if a killed nemo had left it. exit is how
// its installer ended or, if it still runs, how it will end when it is stopped.
// A missing name or creation time is set as Start would.
func (f *FakeDriver) AddRunObject(runObject driver.RunObject, exit driver.Exit) {
	if runObject.Name == "" {
		operation := driver.Operation{
			RunReference:  runObject.RunReference,
			Modifies:      runObject.Modifies,
			PreviousRunID: runObject.PreviousRunID,
		}
		runObject.Name = operation.RunObjectName()
	}
	runObject.StopCommand = "fake stop " + runObject.Name
	if runObject.CreatedAt.IsZero() {
		runObject.CreatedAt = time.Now()
	}
	run := &fakeRun{
		object: runObject,
		log:    newFakeLog(),
		ended:  make(chan struct{}),
	}
	run.stop = sync.OnceFunc(func() { f.endRun(run, exit) })
	if runObject.State != driver.StateRunning {
		run.exit = exit
		run.log.close()
		close(run.ended)
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	f.runs[runObject.Name] = run
}

// Capabilities returns the zero value.
func (f *FakeDriver) Capabilities() driver.Capabilities {
	return driver.Capabilities{}
}

// Start runs the program of the image in the background.
func (f *FakeDriver) Start(ctx context.Context, operation driver.Operation) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	image, _, _ := strings.Cut(operation.Image, "@")
	loadedImage, _, hasDigest := strings.Cut(operation.LoadedImage, "@")
	if hasDigest {
		image = loadedImage
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	runName := operation.RunObjectName()
	if _, ok := f.runs[runName]; ok {
		return errdefs.Errorf(errdefs.ErrAlreadyExists, "another run of %s is still on the target, in run object %s: wait until it ends, or stop it with: fake stop %s", operation.Installation, runName, runName)
	}
	program := f.programs[image]
	if program == nil {
		return fmt.Errorf("image %s: %w", operation.Image, errdefs.ErrNotFound)
	}

	// Only Stop stops an installer. The end of the context of the caller does
	// not.
	runContext, stop := context.WithCancel(context.WithoutCancel(ctx))
	run := &fakeRun{
		object: driver.RunObject{
			RunReference:  operation.RunReference,
			Action:        operation.Action,
			Modifies:      operation.Modifies,
			PreviousRunID: operation.PreviousRunID,
			State:         driver.StateRunning,
			Name:          runName,
			StopCommand:   "fake stop " + runName,
			CreatedAt:     time.Now(),
		},
		log:   newFakeLog(),
		stop:  stop,
		ended: make(chan struct{}),
	}
	f.operations = append(f.operations, operation)
	f.runs[runName] = run

	deployFunc := f.deployFunc
	go func() {
		defer stop()
		exit := program(runContext, operation, event.SinkFunc(func(logEvent event.Event) {
			run.log.write(logEvent.Text + "\n")
		}))
		if deployFunc != nil && exit.Code == 0 && operation.Modifies {
			deployFunc(operation)
		}
		f.endRun(run, exit)
	}()
	return nil
}

// Logs follows what the installer prints.
func (f *FakeDriver) Logs(ctx context.Context, runReference driver.RunReference) (io.ReadCloser, error) {
	run, err := f.findRun(runReference)
	if err != nil {
		return nil, err
	}
	return run.log.newReader(ctx), nil
}

// Wait waits for the end of the installer, and returns the outputs asked for.
func (f *FakeDriver) Wait(ctx context.Context, runReference driver.RunReference, outputPaths map[string]string) (driver.Exit, error) {
	run, err := f.findRun(runReference)
	if err != nil {
		return driver.Exit{}, err
	}
	select {
	case <-ctx.Done():
		return driver.Exit{}, ctx.Err()
	case <-run.ended:
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	exit := run.exit
	exit.Outputs = maps.Clone(run.exit.Outputs)
	maps.DeleteFunc(exit.Outputs, func(outputName string, _ []byte) bool {
		_, ok := outputPaths[outputName]
		return !ok
	})
	return exit, nil
}

// Stop ends the context of the program, and waits until it returns.
func (f *FakeDriver) Stop(ctx context.Context, runReference driver.RunReference) (bool, error) {
	run, err := f.findRun(runReference)
	if err != nil {
		if errdefs.IsNotFound(err) {
			return false, nil
		}
		return false, err
	}
	select {
	case <-run.ended:
		return false, nil
	default:
	}
	run.stop()
	select {
	case <-ctx.Done():
		return true, ctx.Err()
	case <-run.ended:
		return true, nil
	}
}

// List returns the run objects of a stack, sorted by name.
func (f *FakeDriver) List(_ context.Context, stackName string, targetIdentity target.Identity) ([]driver.RunObject, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var runObjects []driver.RunObject
	for _, runName := range slices.Sorted(maps.Keys(f.runs)) {
		runObject := f.runs[runName].object
		if runObject.Stack == stackName && runObject.Target == targetIdentity {
			runObjects = append(runObjects, runObject)
		}
	}
	return runObjects, nil
}

// Remove stops the installer and removes its run object.
func (f *FakeDriver) Remove(ctx context.Context, runReference driver.RunReference) error {
	run, err := f.findRun(runReference)
	if err != nil {
		if errdefs.IsNotFound(err) {
			return nil
		}
		return err
	}
	if _, err := f.Stop(ctx, runReference); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.runs, run.object.Name)
	return nil
}

// Close does nothing.
func (f *FakeDriver) Close() error {
	return nil
}

func (f *FakeDriver) findRun(runReference driver.RunReference) (*fakeRun, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, run := range f.runs {
		if run.object.RunReference == runReference {
			return run, nil
		}
	}
	return nil, errdefs.Errorf(errdefs.ErrNotFound, "no run object found for run %s of %s", runReference.RunID, runReference.Installation)
}

func (f *FakeDriver) endRun(run *fakeRun, exit driver.Exit) {
	run.log.close()
	f.mu.Lock()
	run.object.State = driver.StateExited
	run.object.EndedAt = time.Now()
	run.exit = exit
	f.mu.Unlock()
	close(run.ended)
}
