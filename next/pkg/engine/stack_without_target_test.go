package engine

// A stack whose bundles drive no Docker is not asked for one.

import (
	"context"
	"errors"
	"testing"

	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/driver/drivertest"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/orchestrator"
	"github.com/sntns/nemo/next/pkg/orchestrator/orchestratortest"
	"github.com/sntns/nemo/next/pkg/plan"
	"github.com/sntns/nemo/next/pkg/plugin"
	"github.com/sntns/nemo/next/pkg/records"
	"github.com/sntns/nemo/next/pkg/records/memory"
	"github.com/sntns/nemo/next/pkg/target"
)

const cloudManifest = `
schemaVersion: 1
name: shop
installer: {driver: kubernetes}
remote: docker://registry.example.com/shop/{{.Component}}:{{.Version}}
installations:
  - {name: keeper, bundle: {version: 1.0.0}}
`

const cloudManifestWithOrchestrator = `
schemaVersion: 1
name: shop
target: {orchestrator: swarm}
installer: {driver: kubernetes}
remote: docker://registry.example.com/shop/{{.Component}}:{{.Version}}
installations:
  - {name: keeper, bundle: {version: 1.0.0}}
`

// databaseInstallation is added to a manifest whose stack must need a target.
const databaseInstallation = "  - {name: database, bundle: {version: 16.2.0}}\n"

// clusterDriver runs its installers outside the target, as the kubernetes driver.
type clusterDriver struct {
	*drivertest.FakeDriver
}

func (clusterDriver) Capabilities() driver.Capabilities {
	return driver.Capabilities{RunsOutsideTarget: true}
}

// missingDocker is the orchestrator of a machine that has no Docker.
type missingDocker struct {
	orchestrator.Orchestrator
	connectionCount *int
}

func (missingDocker) Capabilities() target.Capabilities {
	return target.Capabilities{HasDocker: true}
}

func (d missingDocker) GetIdentity(context.Context) (target.Identity, error) {
	*d.connectionCount++
	return target.Identity{}, errors.New("cannot connect to the Docker daemon")
}

func (missingDocker) Close() error {
	return nil
}

// newCloudWorld returns a machine without Docker, whose installers run outside the
// target. The keeper drives no Docker. connectionCount counts the attempts to reach a
// Docker.
func newCloudWorld(t *testing.T) (world *keeperWorld, connectionCount *int) {
	world = newKeeperWorld(t)
	connectionCount = new(int)
	world.engine.plugins.Drivers = driver.Factories{
		"kubernetes": func(plugin.Config) (driver.Driver, error) {
			return clusterDriver{world.driver}, nil
		},
	}
	world.engine.plugins.Orchestrators = orchestrator.Factories{
		"swarm": func(plugin.Config) (orchestrator.Orchestrator, error) {
			return missingDocker{connectionCount: connectionCount}, nil
		},
	}
	return world, connectionCount
}

func TestStackThatNeedsNoDocker(t *testing.T) {
	for name, manifestText := range map[string]string{
		"with an orchestrator":    cloudManifestWithOrchestrator,
		"without an orchestrator": cloudManifest,
	} {
		t.Run(name, func(t *testing.T) {
			world, connectionCount := newCloudWorld(t)
			stack := Stack{
				Manifest:       decodeManifest(t, manifestText),
				RecordsBackend: memory.New(nil),
			}

			// When every command runs
			if _, err := world.engine.PlanUp(t.Context(), stack, UpOptions{}); err != nil {
				t.Fatal(err)
			}
			for range 2 {
				if _, err := world.engine.Up(t.Context(), stack, UpOptions{}); err != nil {
					t.Fatal(err)
				}
			}
			upPlan, err := world.engine.PlanUp(t.Context(), stack, UpOptions{Policy: plan.PolicyOnChange})
			if err != nil {
				t.Fatal(err)
			}
			if len(upPlan.Nodes) != 0 {
				t.Errorf("expected nothing to do, got %v", upPlan)
			}
			if upPlan.Target != "" {
				t.Errorf("expected a plan without target, got %s", upPlan.Target)
			}
			if _, err := world.engine.Apply(t.Context(), stack, upPlan, ApplyOptions{}); err != nil {
				t.Error(err)
			}
			report, err := world.engine.GetStatus(t.Context(), stack, StatusOptions{})
			if err != nil {
				t.Fatal(err)
			}
			if !report.Installations[0].Installed {
				t.Errorf("expected the keeper installed, got %+v", report)
			}
			downOptions := DownOptions{RemoveVolumes: true, RemoveImages: true}
			if _, err := world.engine.Down(t.Context(), stack, downOptions); err != nil {
				t.Fatal(err)
			}

			// Then none tried to reach a Docker
			checkActions(t, world.listActions(), "install keeper", "upgrade keeper", "uninstall keeper")
			if *connectionCount != 0 {
				t.Errorf("expected no attempt to reach a Docker, got %d", *connectionCount)
			}
		})
	}
}

// The stack may need a target now, and not have needed one when the run was killed, or
// the reverse.
func TestUpAfterKillWhenTheNeedOfTargetChanged(t *testing.T) {
	tests := map[string]struct {
		killedRunTarget records.TargetID
		manifest        string
	}{
		"killed on no target, needs one now": {
			killedRunTarget: records.TargetID{},
			manifest:        cloudManifestWithOrchestrator + databaseInstallation,
		},
		"killed on a target, needs none now": {
			killedRunTarget: testTargetID,
			manifest:        cloudManifestWithOrchestrator,
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			// Given a keeper whose upgrade was killed
			world, _ := newCloudWorld(t)
			backend := memory.New(nil)
			installedStack := Stack{
				Manifest:       decodeManifest(t, cloudManifestWithOrchestrator),
				RecordsBackend: backend,
			}
			if _, err := world.engine.Up(t.Context(), installedStack, UpOptions{}); err != nil {
				t.Fatal(err)
			}
			recordKilledRun(t, world.fakeWorld, backend, "keeper", "1.0.0", "01KILLED", "upgrade")
			changeStackRecords(t, world.fakeWorld, installedStack, func(stackRecords *records.StackRecords) {
				stackRecords.Installations["keeper"].PendingRun.Target = test.killedRunTarget
			})
			world.lastSerial++
			killedUpgrade := driver.RunObject{
				RunReference: driver.RunReference{
					Stack:        "shop",
					Installation: "keeper",
					RunID:        "01KILLED",
					Target:       test.killedRunTarget,
				},
				Action:   "upgrade",
				Modifies: true,
				State:    driver.StateExited,
			}
			world.driver.AddRunObject(killedUpgrade, driver.Exit{
				Outputs: map[string][]byte{"tfstate": []byte("serial-2")},
			})

			// When the next up runs, now that the Docker answers
			world.setTarget(world.target)
			stack := Stack{
				Manifest:       decodeManifest(t, test.manifest),
				RecordsBackend: backend,
			}
			if _, err := world.engine.Up(t.Context(), stack, UpOptions{}); err != nil {
				t.Fatal(err)
			}

			// Then the end of the killed run is recorded, with the state that it left
			killedRun := findRun(t, world.fakeWorld, backend, "keeper", "01KILLED")
			if killedRun.Status != records.Succeeded {
				t.Errorf("expected the killed run recorded as succeeded, got %+v", killedRun)
			}
			if len(world.staleRuns) > 0 {
				t.Errorf("expected the keeper to get its last state, got %v", world.staleRuns)
			}
		})
	}
}

func TestUpBundleThatNeedsMissingTarget(t *testing.T) {
	t.Run("orchestrator that does not answer", func(t *testing.T) {
		world, _ := newCloudWorld(t)
		stack := Stack{
			Manifest:       decodeManifest(t, cloudManifestWithOrchestrator+databaseInstallation),
			RecordsBackend: memory.New(nil),
		}
		_, err := world.engine.Up(t.Context(), stack, UpOptions{})
		checkErrorContains(t, err, "cannot connect to the Docker daemon")
		checkActions(t, world.listActions())
	})

	t.Run("no orchestrator", func(t *testing.T) {
		world, _ := newCloudWorld(t)
		stack := Stack{
			Manifest:       decodeManifest(t, cloudManifest+databaseInstallation),
			RecordsBackend: memory.New(nil),
		}
		_, err := world.engine.Up(t.Context(), stack, UpOptions{})
		if !errors.Is(err, errdefs.ErrInvalid) {
			t.Errorf("expected error %v, got %v", errdefs.ErrInvalid, err)
		}
		checkErrorContains(t, err, "target.orchestrator: required to deploy database")
		checkActions(t, world.listActions())
	})
}

// The docker driver runs every installer on the target, even one that drives no Docker.
func TestUpDriverThatRunsOnTheTarget(t *testing.T) {
	world, connectionCount := newCloudWorld(t)
	world.engine.plugins.Drivers = driver.Factories{"kubernetes": world.driver.Open}
	stack := Stack{
		Manifest:       decodeManifest(t, cloudManifestWithOrchestrator),
		RecordsBackend: memory.New(nil),
	}

	_, err := world.engine.Up(t.Context(), stack, UpOptions{})

	if err == nil {
		t.Error("expected an error without Docker, got none")
	}
	if *connectionCount != 1 {
		t.Errorf("expected one attempt to reach the Docker, got %d", *connectionCount)
	}
	checkActions(t, world.listActions())
}

// undeletableNetworkOrchestrator is a target that may refuse to remove a network. It
// counts the commands that reach it.
type undeletableNetworkOrchestrator struct {
	*orchestratortest.FakeOrchestrator
	isRemovalRefused *bool
	connectionCount  *int
}

func (o undeletableNetworkOrchestrator) RemoveNetwork(ctx context.Context, networkName string) error {
	if *o.isRemovalRefused {
		return errors.New("connection reset by peer")
	}
	return o.FakeOrchestrator.RemoveNetwork(ctx, networkName)
}

func (o undeletableNetworkOrchestrator) GetIdentity(ctx context.Context) (target.Identity, error) {
	*o.connectionCount++
	return o.FakeOrchestrator.GetIdentity(ctx)
}

// Once nothing is installed, the stack needs no target. A down still reaches it for what
// is left there: a network that could not be removed, and the volumes if they are asked
// for.
func TestDownReachesTheTargetForWhatIsLeft(t *testing.T) {
	// Given a stack that was uninstalled, but for its network and a volume
	world := newFakeWorld(t)
	world.engine.plugins.Drivers = driver.Factories{
		"docker": func(plugin.Config) (driver.Driver, error) {
			return clusterDriver{world.driver}, nil
		},
	}
	isRemovalRefused := true
	connectionCount := 0
	world.wrapOrchestrator(func(fakeOrchestrator *orchestratortest.FakeOrchestrator) orchestrator.Orchestrator {
		return undeletableNetworkOrchestrator{
			FakeOrchestrator: fakeOrchestrator,
			isRemovalRefused: &isRemovalRefused,
			connectionCount:  &connectionCount,
		}
	})
	stack := Stack{
		Manifest:       decodeManifest(t, shopManifest),
		RecordsBackend: memory.New(nil),
	}
	if _, err := world.engine.Up(t.Context(), stack, UpOptions{}); err != nil {
		t.Fatal(err)
	}
	world.addInstallationVolume("database", "shop_database_data")
	if _, err := world.engine.Down(t.Context(), stack, DownOptions{}); err == nil {
		t.Fatal("expected the error of the network that stays, got none")
	}

	// When the target removes networks again, then the next down removes that one
	isRemovalRefused = false
	if _, err := world.engine.Down(t.Context(), stack, DownOptions{}); err != nil {
		t.Errorf("expected the network removed, got %v", err)
	}
	if world.target.HasNetwork("shop_default") {
		t.Errorf("expected the network removed, got the calls %v", world.target.Calls())
	}

	// When nothing is left to remove, then a down does not reach the target
	connectionCountBefore := connectionCount
	if _, err := world.engine.Down(t.Context(), stack, DownOptions{}); err != nil {
		t.Error(err)
	}
	if connectionCount != connectionCountBefore {
		t.Errorf("expected the target not reached, got %d connections", connectionCount-connectionCountBefore)
	}

	// When the volumes are asked for, then it does
	if _, err := world.engine.Down(t.Context(), stack, DownOptions{RemoveVolumes: true}); err != nil {
		t.Error(err)
	}
	if world.target.HasVolume("shop_database_data") {
		t.Errorf("expected the volume removed, got the calls %v", world.target.Calls())
	}
}
