package enginetest

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/go-containerregistry/pkg/authn"

	"github.com/sntns/nemo/next/pkg/bundle"
	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/engine"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/orchestrator"
	"github.com/sntns/nemo/next/pkg/orchestrator/orchestratortest"
	"github.com/sntns/nemo/next/pkg/plugin"
	"github.com/sntns/nemo/next/pkg/records"
	"github.com/sntns/nemo/next/pkg/target"
)

// How long a call of each port takes on a real target.
const (
	connectDuration      = 2 * time.Second
	pullBundleDuration   = 6 * time.Second
	inspectDuration      = time.Second
	changeDuration       = time.Second
	pullImageDuration    = 12 * time.Second
	stopDuration         = 10 * time.Second
	removeVolumeDuration = 15 * time.Second
)

// Plugins returns plugins that do what the given ones do, and add their calls to the
// tape. The orchestrators must be those of an orchestratortest.FakeTarget.
func (t *Tape) Plugins(plugins engine.Plugins) engine.Plugins {
	drivers := driver.Factories{}
	for driverName, openDriver := range plugins.Drivers {
		drivers[driverName] = func(config plugin.Config) (driver.Driver, error) {
			openedDriver, err := openDriver(config)
			if err != nil {
				return nil, err
			}
			return &tapedDriver{
				Driver: openedDriver,
				tape:   t,
				events: event.SinkOrDiscard(config.Events),
			}, nil
		}
	}

	orchestrators := orchestrator.Factories{}
	for orchestratorName, openOrchestrator := range plugins.Orchestrators {
		orchestrators[orchestratorName] = func(config plugin.Config) (orchestrator.Orchestrator, error) {
			openedOrchestrator, err := openOrchestrator(config)
			if err != nil {
				return nil, err
			}
			return tapedOrchestrator{
				FakeOrchestrator: openedOrchestrator.(*orchestratortest.FakeOrchestrator),
				tape:             t,
			}, nil
		}
	}

	recordsStores := records.StoreFactories{}
	for scheme, openStore := range plugins.Records {
		recordsStores[scheme] = func(location records.Location) (records.Store, error) {
			openedStore, err := openStore(location)
			if err != nil {
				return nil, err
			}
			return tapedStore{
				Store: openedStore,
				tape:  t,
			}, nil
		}
	}

	return engine.Plugins{
		Drivers:       drivers,
		Orchestrators: orchestrators,
		Records:       recordsStores,
		Bundles: func(keychain authn.Keychain) bundle.Source {
			return tapedBundleSource{
				source: plugins.Bundles(keychain),
				tape:   t,
			}
		},
		ValueStore:        plugins.ValueStore,
		ProjectValidators: plugins.ProjectValidators,
		Keychain:          plugins.Keychain,
	}
}

type tapedBundleSource struct {
	source bundle.Source
	tape   *Tape
}

func (s tapedBundleSource) Pull(ctx context.Context, address, digest string) (bundle.PulledBundle, error) {
	bundleName := address[strings.LastIndex(address, "/")+1:]
	defer s.tape.RecordCall("BundleSource.Pull %s", bundleName)()
	if err := sleep(ctx, pullBundleDuration); err != nil {
		return bundle.PulledBundle{}, err
	}
	return s.source.Pull(ctx, address, digest)
}

// tapedDriver is a driver that lasts as long as the docker driver, and emits the same
// events.
type tapedDriver struct {
	driver.Driver
	tape   *Tape
	events event.Sink
}

// Start pulls the image of the installer, the first time.
func (d *tapedDriver) Start(ctx context.Context, operation driver.Operation) error {
	imageName, _, _ := strings.Cut(operation.Image, "@")
	d.tape.mutex.Lock()
	isPulled := d.tape.pulledImages[imageName]
	d.tape.pulledImages[imageName] = true
	d.tape.mutex.Unlock()

	if !isPulled {
		endCall := d.tape.RecordCall("Driver.Start %s: pull the image", operation.Installation)
		pullStep := event.Event{
			RunID:    operation.RunID,
			Action:   event.ActionPull,
			Resource: "image:" + imageName,
		}
		err := event.RunStep(d.events, pullStep, func() error {
			return sleep(ctx, pullImageDuration)
		})
		endCall()
		if err != nil {
			return err
		}
	}
	return d.Driver.Start(ctx, operation)
}

func (d *tapedDriver) Wait(ctx context.Context, runReference driver.RunReference, outputPaths map[string]string) (driver.Exit, error) {
	defer d.tape.RecordCall("Driver.Wait %s", runReference.Installation)()
	return d.Driver.Wait(ctx, runReference, outputPaths)
}

func (d *tapedDriver) Stop(ctx context.Context, runReference driver.RunReference) (bool, error) {
	defer d.tape.RecordCall("Driver.Stop %s", runReference.Installation)()
	return d.Driver.Stop(ctx, runReference)
}

type tapedOrchestrator struct {
	*orchestratortest.FakeOrchestrator
	tape *Tape
}

func (o tapedOrchestrator) GetIdentity(ctx context.Context) (target.Identity, error) {
	defer o.tape.RecordCall("Orchestrator.GetIdentity")()
	if err := sleep(ctx, connectDuration); err != nil {
		return target.Identity{}, err
	}
	return o.FakeOrchestrator.GetIdentity(ctx)
}

func (o tapedOrchestrator) InspectNetworks(ctx context.Context, networks []target.Network) ([]target.NetworkInspection, error) {
	defer o.tape.RecordCall("Orchestrator.InspectNetworks")()
	if err := sleep(ctx, inspectDuration); err != nil {
		return nil, err
	}
	return o.FakeOrchestrator.InspectNetworks(ctx, networks)
}

func (o tapedOrchestrator) CreateNetwork(ctx context.Context, network target.Network) error {
	defer o.tape.RecordCall("Orchestrator.CreateNetwork %s", network.Name)()
	if err := sleep(ctx, changeDuration); err != nil {
		return err
	}
	return o.FakeOrchestrator.CreateNetwork(ctx, network)
}

func (o tapedOrchestrator) RecreateNetwork(ctx context.Context, network target.Network) error {
	defer o.tape.RecordCall("Orchestrator.RecreateNetwork %s", network.Name)()
	if err := sleep(ctx, changeDuration); err != nil {
		return err
	}
	return o.FakeOrchestrator.RecreateNetwork(ctx, network)
}

func (o tapedOrchestrator) RemoveNetwork(ctx context.Context, networkName string) error {
	defer o.tape.RecordCall("Orchestrator.RemoveNetwork %s", networkName)()
	if err := sleep(ctx, changeDuration); err != nil {
		return err
	}
	return o.FakeOrchestrator.RemoveNetwork(ctx, networkName)
}

func (o tapedOrchestrator) CreateVolume(ctx context.Context, volume target.Volume) error {
	defer o.tape.RecordCall("Orchestrator.CreateVolume %s", volume.Name)()
	if err := sleep(ctx, changeDuration); err != nil {
		return err
	}
	return o.FakeOrchestrator.CreateVolume(ctx, volume)
}

func (o tapedOrchestrator) RemoveVolume(ctx context.Context, volumeName string) error {
	defer o.tape.RecordCall("Orchestrator.RemoveVolume %s", volumeName)()
	if err := sleep(ctx, removeVolumeDuration); err != nil {
		return err
	}
	return o.FakeOrchestrator.RemoveVolume(ctx, volumeName)
}

type tapedStore struct {
	records.Store
	tape *Tape
}

func (s tapedStore) Lock(ctx context.Context, lockInfo records.LockInfo) (string, error) {
	lockID, err := s.Store.Lock(ctx, lockInfo)
	if errors.Is(err, context.Canceled) {
		return lockID, err
	}
	lockResult := "taken"
	if err != nil {
		lockResult = "held by another"
	}
	s.tape.RecordCall("Store.Lock %s: %s", lockInfo.Operation, lockResult)()
	return lockID, err
}

// NewInstallerProgram returns the program of an installer that prints lines, and waits for
// delayAfterLine after each one. In a line, NAME is replaced with the name of the
// installation on the target. When it is stopped, it lasts as long as a container that
// stops.
func NewInstallerProgram(delayAfterLine time.Duration, lines []string, exit driver.Exit) func(context.Context, driver.Operation, event.Sink) driver.Exit {
	return func(ctx context.Context, operation driver.Operation, events event.Sink) driver.Exit {
		installationTargetName := operation.Stack + "_" + operation.Installation
		for _, line := range lines {
			events.Emit(event.Event{
				Kind: event.Log,
				Text: strings.ReplaceAll(line, "NAME", installationTargetName),
			})
			if err := sleep(ctx, delayAfterLine); err != nil {
				time.Sleep(stopDuration)
				return driver.Exit{
					Code:    143,
					Message: "stopped; the installer exited with code 143",
				}
			}
		}
		return exit
	}
}
