package engine

import (
	"context"
	"sync"

	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/driver/drivertest"
	"github.com/sntns/nemo/next/pkg/orchestrator/orchestratortest"
	"github.com/sntns/nemo/next/pkg/plugin"
	"github.com/sntns/nemo/next/pkg/records"
	"github.com/sntns/nemo/next/pkg/target"
)

// neverKilled is a callsBeforeKill that no process reaches.
const neverKilled = -1

// killableProcess is a nemo that is killed at one of its calls to the driver, to the
// target or to the records. From that call on, everything it calls returns errDead and
// does nothing.
type killableProcess struct {
	mutex sync.Mutex
	// callsBeforeKill is how many calls succeed before the one that kills it.
	callsBeforeKill int
	// completesLastCall is true if what the last call asked for is done, though nemo
	// does not get the answer.
	completesLastCall bool
	isKilled          bool
}

// call makes a call of the process, unless it is dead.
func (p *killableProcess) call(function func() error) error {
	p.mutex.Lock()
	wasKilled := p.isKilled
	if p.callsBeforeKill == 0 {
		p.isKilled = true
	}
	p.callsBeforeKill--
	isKilled := p.isKilled
	p.mutex.Unlock()

	if !isKilled {
		return function()
	}
	if !wasKilled && p.completesLastCall {
		_ = function() // nobody is there to read its error
	}
	return errDead
}

func (p *killableProcess) hasBeenKilled() bool {
	p.mutex.Lock()
	defer p.mutex.Unlock()
	return p.isKilled
}

// killableDriver is the driver as a killable process calls it.
type killableDriver struct {
	*drivertest.FakeDriver
	process *killableProcess
}

func (d killableDriver) Open(plugin.Config) (driver.Driver, error) {
	return d, nil
}

func (d killableDriver) Start(ctx context.Context, operation driver.Operation) error {
	return d.process.call(func() error {
		return d.FakeDriver.Start(ctx, operation)
	})
}

func (d killableDriver) Wait(ctx context.Context, runReference driver.RunReference, outputPaths map[string]string) (driver.Exit, error) {
	var exit driver.Exit
	err := d.process.call(func() error {
		var waitError error
		exit, waitError = d.FakeDriver.Wait(ctx, runReference, outputPaths)
		return waitError
	})
	return exit, err
}

func (d killableDriver) List(ctx context.Context, stackName string, targetIdentity target.Identity) ([]driver.RunObject, error) {
	var runObjects []driver.RunObject
	err := d.process.call(func() error {
		var listError error
		runObjects, listError = d.FakeDriver.List(ctx, stackName, targetIdentity)
		return listError
	})
	return runObjects, err
}

func (d killableDriver) Remove(ctx context.Context, runReference driver.RunReference) error {
	return d.process.call(func() error {
		return d.FakeDriver.Remove(ctx, runReference)
	})
}

// killableOrchestrator is the target as a killable process calls it.
type killableOrchestrator struct {
	*orchestratortest.FakeOrchestrator
	process *killableProcess
}

func (o killableOrchestrator) CreateNetwork(ctx context.Context, network target.Network) error {
	return o.process.call(func() error {
		return o.FakeOrchestrator.CreateNetwork(ctx, network)
	})
}

func (o killableOrchestrator) RemoveNetwork(ctx context.Context, networkName string) error {
	return o.process.call(func() error {
		return o.FakeOrchestrator.RemoveNetwork(ctx, networkName)
	})
}

func (o killableOrchestrator) CreateVolume(ctx context.Context, volume target.Volume) error {
	return o.process.call(func() error {
		return o.FakeOrchestrator.CreateVolume(ctx, volume)
	})
}

func (o killableOrchestrator) RemoveVolume(ctx context.Context, volumeName string) error {
	return o.process.call(func() error {
		return o.FakeOrchestrator.RemoveVolume(ctx, volumeName)
	})
}

// killableBackend is the records as a killable process writes them.
type killableBackend struct {
	records.Backend
	process *killableProcess
}

func (b killableBackend) Put(ctx context.Context, document []byte) error {
	return b.process.call(func() error {
		return b.Backend.Put(ctx, document)
	})
}
