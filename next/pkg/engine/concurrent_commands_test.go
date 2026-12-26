package engine

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/driver/drivertest"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/plugin"
	"github.com/sntns/nemo/next/pkg/records/memory"
	"github.com/sntns/nemo/next/pkg/target"
)

// The lock of the home makes one up wait for the other. A command that reads the records
// at the same time gets a complete document.
func TestConcurrentUpsOfOneStack(t *testing.T) {
	world := newFakeWorld(t)
	world.driver.RegisterProgram("registry.example.com/shop/database:16.2.0-installer", func(context.Context, driver.Operation, event.Sink) driver.Exit {
		time.Sleep(50 * time.Millisecond)
		return driver.Exit{Outputs: map[string][]byte{"url": []byte("postgres://shop_database:5432")}}
	})
	shop := Stack{Manifest: decodeManifest(t, shopManifest)}

	// When two ups run at once, while the records are read again and again
	upErrors := make([]error, 2)
	var ups sync.WaitGroup
	for i := range upErrors {
		ups.Go(func() {
			_, upErrors[i] = world.engine.Up(t.Context(), shop, UpOptions{})
		})
	}
	upsEnded := make(chan struct{})
	var readErrors []error
	var reader sync.WaitGroup
	reader.Go(func() {
		for {
			select {
			case <-upsEnded:
				return
			default:
			}
			if _, _, err := world.engine.GetRecords(t.Context(), shop); err != nil {
				readErrors = append(readErrors, err)
			}
		}
	})
	ups.Wait()
	close(upsEnded)
	reader.Wait()

	// Then both succeed, one after the other
	if err := errors.Join(upErrors...); err != nil {
		t.Fatal(err)
	}
	if len(readErrors) > 0 {
		t.Errorf("expected the records readable at any time, got %d errors, first %v", len(readErrors), readErrors[0])
	}
	expectedActions := []string{"install database", "install api", "upgrade database", "upgrade api"}
	if actions := world.listActions(); !slices.Equal(actions, expectedActions) {
		t.Errorf("expected the runs %v, got %v", expectedActions, actions)
	}
}

// A home and a Terraform state may have the same stack on the same target, and they share no
// lock. The name of the run object keeps two installers of one installation apart, even if
// both ups were planned before one of them started.
func TestConcurrentUpsWithSeparateRecords(t *testing.T) {
	// Given an installer that waits for a second one, which must not come
	world := newFakeWorld(t)
	var mutex sync.Mutex
	runningCount := 0
	highestRunningCount := 0
	secondInstallerStarted := make(chan struct{})
	closeSecondInstallerStarted := sync.OnceFunc(func() { close(secondInstallerStarted) })
	world.driver.RegisterProgram("registry.example.com/shop/database:16.2.0-installer", func(context.Context, driver.Operation, event.Sink) driver.Exit {
		mutex.Lock()
		runningCount++
		highestRunningCount = max(highestRunningCount, runningCount)
		if runningCount == 2 {
			closeSecondInstallerStarted()
		}
		mutex.Unlock()

		select {
		case <-secondInstallerStarted:
		case <-time.After(300 * time.Millisecond):
		}

		mutex.Lock()
		runningCount--
		mutex.Unlock()
		return driver.Exit{Outputs: map[string][]byte{"url": []byte("postgres://shop_database:5432")}}
	})
	// The network is there: neither up fails because the other one creates it.
	world.target.AddNetwork("shop", target.Network{Name: "shop_default", Hash: "sha256:former"})

	// When two ups run at once, each with its own records
	var ups sync.WaitGroup
	for range 2 {
		ups.Go(func() {
			// One of them may be refused.
			_, _ = world.engine.Up(t.Context(), Stack{Manifest: decodeManifest(t, shopManifest), RecordsBackend: memory.New(nil)}, UpOptions{})
		})
	}
	ups.Wait()

	// Then the installers of database never run together
	if highestRunningCount != 1 {
		t.Errorf("expected one installer of database at a time, got %d", highestRunningCount)
	}
}

// upDuringWaitDriver is the driver of a command, during which another command goes up: once
// its installer ended, and before it has read its outputs.
type upDuringWaitDriver struct {
	*drivertest.FakeDriver
	up func()
}

func (d upDuringWaitDriver) Open(plugin.Config) (driver.Driver, error) {
	return d, nil
}

func (d upDuringWaitDriver) Wait(ctx context.Context, runReference driver.RunReference, outputPaths map[string]string) (driver.Exit, error) {
	if exit, err := d.FakeDriver.Wait(ctx, runReference, outputPaths); err != nil {
		return exit, err
	}
	d.up()
	return d.FakeDriver.Wait(ctx, runReference, outputPaths)
}

// The action look modifies nothing and takes no lock, so an up may run at the same time. It
// must leave the run object of look to the command that reads its answer.
func TestUpDuringInvokeKeepsItsRunObject(t *testing.T) {
	// Given an invoke of look during which the stack goes up
	world := newVaultWorld(t)
	stack := world.installVault(t)
	world.exit = driver.Exit{Outputs: map[string][]byte{"receipt": []byte("all of it")}}
	invokeDriver := upDuringWaitDriver{
		FakeDriver: world.driver,
		up: func() {
			world.engine.plugins.Drivers = driver.Factories{"docker": world.driver.Open}
			if _, err := world.engine.Up(t.Context(), stack, UpOptions{}); err != nil {
				t.Error(err)
			}
		},
	}
	world.engine.plugins.Drivers = driver.Factories{"docker": invokeDriver.Open}

	// When it is invoked, then it gets its answer
	result, err := world.engine.Invoke(t.Context(), stack, "vault", "look", InvokeOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if result.Outputs["receipt"] != "all of it" {
		t.Errorf("expected its receipt, got %q", result.Outputs)
	}
	operations := world.driver.Operations()
	if lastAction := operations[len(operations)-1].Action; lastAction != "upgrade" {
		t.Fatalf("expected an upgrade during the invoke, got %s", lastAction)
	}

	// And its run object is removed once it is read
	if runObjectActions := world.listRunObjectActions(t); slices.Contains(runObjectActions, "look vault") {
		t.Errorf("expected no run object of look left, got %v", runObjectActions)
	}
}
