package engine

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"testing"

	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/driver/drivertest"
	"github.com/sntns/nemo/next/pkg/plan"
	"github.com/sntns/nemo/next/pkg/plugin"
	"github.com/sntns/nemo/next/pkg/records"
	"github.com/sntns/nemo/next/pkg/records/file"
	"github.com/sntns/nemo/next/pkg/records/s3"
	"github.com/sntns/nemo/next/pkg/records/s3/s3fake"
)

// errDead is what a killed nemo gets from every call.
var errDead = errors.New("this nemo is dead")

// writeFault is what happens to one write of the records.
type writeFault string

const (
	killedBeforeWrite writeFault = "nemo killed before the write"
	killedAfterWrite  writeFault = "nemo killed after the write"
	writeRefused      writeFault = "write refused"
	answerLost        writeFault = "write done, answer lost"
)

// faultyCommand is a command that has one fault, at one of its writes of the records.
type faultyCommand struct {
	fault             writeFault
	faultyWriteNumber int

	mutex      sync.Mutex
	writeCount int
	killed     bool
}

func (c *faultyCommand) isKilled() bool {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	return c.killed
}

// startWrite counts a write. It returns whether the write is done, and the error that the
// command gets from it. Both are possible: the answer of a write that is done may be lost.
func (c *faultyCommand) startWrite() (isDone bool, err error) {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	if c.killed {
		return false, errDead
	}
	c.writeCount++
	if c.writeCount != c.faultyWriteNumber {
		return true, nil
	}
	switch c.fault {
	case killedBeforeWrite:
		c.killed = true
		return false, errDead
	case killedAfterWrite:
		c.killed = true
		return true, errDead
	case answerLost:
		return true, errors.New("connection reset by peer")
	default:
		return false, errors.New("503 slow down")
	}
}

// faultyDriver is the driver of a faulty command. A killed nemo starts and removes nothing.
type faultyDriver struct {
	*drivertest.FakeDriver
	command *faultyCommand
}

func (d faultyDriver) Open(plugin.Config) (driver.Driver, error) {
	return d, nil
}

func (d faultyDriver) Start(ctx context.Context, operation driver.Operation) error {
	if d.command.isKilled() {
		return errDead
	}
	return d.FakeDriver.Start(ctx, operation)
}

func (d faultyDriver) Remove(ctx context.Context, runReference driver.RunReference) error {
	if d.command.isKilled() {
		return errDead
	}
	return d.FakeDriver.Remove(ctx, runReference)
}

// recordsLocation is where the records of a test are.
type recordsLocation interface {
	// open opens the records for a command without fault.
	open() records.Backend
	// openFaulty opens the records for a faulty command.
	openFaulty(command *faultyCommand) records.Backend
}

// homeLocation has the records in the home of nemo. The lock of a killed nemo ends with
// it, as a flock does, so a write is a Put.
type homeLocation struct {
	folder string
}

func (h homeLocation) open() records.Backend {
	return file.New(h.folder)
}

func (h homeLocation) openFaulty(command *faultyCommand) records.Backend {
	return faultyBackend{Backend: file.New(h.folder), command: command}
}

type faultyBackend struct {
	records.Backend
	command *faultyCommand
}

func (b faultyBackend) Put(ctx context.Context, document []byte) error {
	isDone, err := b.command.startWrite()
	if !isDone {
		return err
	}
	return errors.Join(err, b.Backend.Put(ctx, document))
}

// bucketLocation has the records in an S3 bucket. The lock is an object of the bucket,
// which a killed nemo leaves: to take it and to release it are writes too.
type bucketLocation struct {
	bucket *s3fake.Bucket
}

func (b bucketLocation) open() records.Backend {
	b.bucket.FailCall = nil
	return s3.New(b.bucket, "example-state", "nemo/shop")
}

func (b bucketLocation) openFaulty(command *faultyCommand) records.Backend {
	b.bucket.FailCall = func(call, _ string) (bool, error) {
		if call != "Get" {
			return command.startWrite()
		}
		if command.isKilled() {
			return false, errDead
		}
		return false, nil
	}
	return s3.New(b.bucket, "example-state", "nemo/shop")
}

// writeFaultCase is a command on the stack of keeper, and what was there before it.
type writeFaultCase struct {
	name        string
	isInstalled bool
	// killedRunAction is the action of a run that a killed nemo left, and that the
	// records do not have.
	killedRunAction string
	upOptions       UpOptions
	// invokedAction is the action that the command invokes. If it is empty, the command is
	// an up.
	invokedAction string
	// minimumRunCount is how many installers must have run at the end, at least.
	minimumRunCount int
}

// A command writes the records several times. Whatever happens to one of these writes, the
// next up succeeds, starts from the last state, and leaves no run object.
func TestUpAfterRecordsWriteFault(t *testing.T) {
	tests := []writeFaultCase{
		{
			name:            "up",
			isInstalled:     true,
			minimumRunCount: 2,
		},
		{
			// PolicyOnChange acts only on what the records say: they must say that the upgrade that
			// was found has to run again.
			name:            "up that finds an upgrade",
			isInstalled:     true,
			killedRunAction: "upgrade",
			upOptions:       UpOptions{Policy: plan.PolicyOnChange},
			minimumRunCount: 2,
		},
		{
			name:            "up that finds an install",
			killedRunAction: "install",
			minimumRunCount: 1,
		},
		{
			name:            "invoke",
			isInstalled:     true,
			invokedAction:   "compact",
			minimumRunCount: 2,
		},
	}
	locations := []struct {
		name string
		open func(t *testing.T) recordsLocation
	}{
		{
			name: "home",
			open: func(t *testing.T) recordsLocation {
				return homeLocation{folder: filepath.Join(t.TempDir(), "records")}
			},
		},
		{
			name: "bucket",
			open: func(*testing.T) recordsLocation {
				return bucketLocation{bucket: s3fake.New()}
			},
		},
	}
	faults := []writeFault{killedBeforeWrite, killedAfterWrite, writeRefused, answerLost}

	for _, tc := range tests {
		for _, location := range locations {
			for _, fault := range faults {
				// The fault is at the first write, then at the second one, until the command ends
				// without having made that many writes.
				for writeNumber := 1; ; writeNumber++ {
					command := &faultyCommand{fault: fault, faultyWriteNumber: writeNumber}
					testName := fmt.Sprintf("%s/%s/%s/write %02d", tc.name, location.name, fault, writeNumber)
					t.Run(testName, func(t *testing.T) {
						testUpAfterFaultyCommand(t, tc, location.open(t), command)
					})
					if command.writeCount < writeNumber {
						break
					}
				}
			}
		}
	}
}

func testUpAfterFaultyCommand(t *testing.T, tc writeFaultCase, location recordsLocation, command *faultyCommand) {
	world := newKeeperWorld(t)
	stack := newKeeperStack(t, "1.0.0", nil)

	// Given the stack as it was before the command
	world.engine.plugins.Records = newBackendFactories(location.open)
	if tc.isInstalled {
		if _, err := world.engine.Up(t.Context(), stack, tc.upOptions); err != nil {
			t.Fatal(err)
		}
	}
	if tc.killedRunAction != "" {
		world.addKilledRun("01LEFT", tc.killedRunAction)
	}

	// When one write of the command has a fault
	world.engine.plugins.Records = newBackendFactories(func() records.Backend {
		return location.openFaulty(command)
	})
	world.engine.plugins.Drivers = driver.Factories{"docker": faultyDriver{FakeDriver: world.driver, command: command}.Open}
	var commandError error
	if tc.invokedAction != "" {
		_, commandError = world.engine.Invoke(t.Context(), stack, "keeper", tc.invokedAction, InvokeOptions{})
	} else {
		_, commandError = world.engine.Up(t.Context(), stack, tc.upOptions)
	}
	if command.writeCount < command.faultyWriteNumber {
		// The command ended before it could have the fault.
		if commandError != nil {
			t.Errorf("expected the command without fault to succeed, got %v", commandError)
		}
		return
	}

	// Then the next up succeeds
	world.engine.plugins.Records = newBackendFactories(location.open)
	world.engine.plugins.Drivers = driver.Factories{"docker": world.driver.Open}
	releaseLock(t, location.open())
	if _, err := world.engine.Up(t.Context(), stack, tc.upOptions); err != nil {
		t.Fatalf("expected the next up to succeed, got %v; the command with the fault gave %v", err, commandError)
	}
	stackRecords, _, err := world.engine.GetRecords(t.Context(), stack)
	if err != nil {
		t.Fatal(err)
	}
	if lastRun := stackRecords.Installations["keeper"].LastRun(); lastRun.Status != records.Succeeded {
		t.Errorf("expected the last run recorded succeeded, got %+v", lastRun)
	}
	if len(world.staleRuns) > 0 {
		t.Errorf("expected each run to start from the last state, got %v", world.staleRuns)
	}
	if runObjectActions := world.listRunObjectActions(t); len(runObjectActions) > 0 {
		t.Errorf("expected no run object left, got %v", runObjectActions)
	}
	if actions := world.listActions(); len(actions) < tc.minimumRunCount {
		t.Errorf("expected at least %d runs, got %v", tc.minimumRunCount, actions)
	}
	if t.Failed() {
		t.Logf("the command with the fault gave %v", commandError)
	}
}

// newBackendFactories returns factories that open every home with this function.
func newBackendFactories(open func() records.Backend) records.BackendFactories {
	return records.BackendFactories{
		file.Scheme: func(records.Location) (records.Backend, error) {
			return open(), nil
		},
	}
}

// releaseLock releases the lock that a killed nemo left in a bucket, as nemo stack unlock
// does.
func releaseLock(t *testing.T, backend records.Backend) {
	t.Helper()
	lockID, err := backend.Lock(t.Context(), records.LockInfo{ID: "01UNLOCK", Operation: "test"})
	var lockError *records.LockError
	if errors.As(err, &lockError) {
		lockID = lockError.Info.ID
	} else if err != nil {
		t.Fatal(err)
	}
	if err := backend.Unlock(t.Context(), lockID); err != nil {
		t.Fatal(err)
	}
}
