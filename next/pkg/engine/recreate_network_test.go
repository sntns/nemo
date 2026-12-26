package engine

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/sntns/nemo/next/internal/load"
	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/orchestrator"
	"github.com/sntns/nemo/next/pkg/orchestrator/orchestratortest"
	"github.com/sntns/nemo/next/pkg/plan"
	"github.com/sntns/nemo/next/pkg/plan/plantest"
	"github.com/sntns/nemo/next/pkg/records/memory"
	"github.com/sntns/nemo/next/pkg/target"
)

// wholeStackUps are the two ways to bring a whole stack up.
var wholeStackUps = []struct {
	name    string
	options UpOptions
}{
	{
		name:    "nemo up",
		options: UpOptions{},
	},
	{
		name: "terraform apply",
		options: UpOptions{
			Policy:        plan.PolicyOnChange,
			CheckStatuses: true,
		},
	},
}

// setNetworkHash changes the declaration of the network of the stack: the next up finds
// it with that hash.
func (w *fakeWorld) setNetworkHash(hash string) {
	w.engine.renderer = resourceRenderer{func(installationName string, installationBundle load.Bundle) load.BundleResources {
		if !installationBundle.IsBuiltByNemo() {
			return load.BundleResources{}
		}
		return load.BundleResources{
			ServiceNames: []string{installationName},
			Networks:     []target.Network{{Name: "shop_default", Hash: hash}},
		}
	}}
}

// getNetworkID returns the ID of the network of the stack, or an empty one if the target
// does not have it. A network that is made again has another ID.
func (w *fakeWorld) getNetworkID(t *testing.T) string {
	t.Helper()
	inspections, err := w.target.OpenStack("shop").InspectNetworks(t.Context(), []target.Network{{Name: "shop_default"}})
	if err != nil {
		t.Fatal(err)
	}
	return inspections[0].ID
}

func newShopAttachment(installationName string) target.Attachment {
	return target.Attachment{
		Stack:        "shop",
		Installation: installationName,
		Service:      installationName,
	}
}

func TestUpChangedNetwork(t *testing.T) {
	for _, tc := range wholeStackUps {
		t.Run(tc.name, func(t *testing.T) {
			// Given an installed stack, whose network changed
			world := newFakeWorld(t)
			world.setNetworkHash("sha256:one")
			shop := Stack{
				Manifest:       decodeManifest(t, shopManifest),
				RecordsBackend: memory.New(nil),
			}
			_, err := world.engine.Up(t.Context(), shop, UpOptions{})
			if err != nil {
				t.Fatal(err)
			}
			formerNetworkID := world.getNetworkID(t)
			actionCount := len(world.listActions())
			world.setNetworkHash("sha256:two")

			// When the stack is brought up
			result, err := world.engine.Up(t.Context(), shop, tc.options)
			if err != nil {
				t.Fatal(err)
			}

			// Then the network is made again, and all that is on it is upgraded
			networkNode, _ := result.Plan.Node("network:shop_default")
			if networkNode.Action != plan.ActionRecreate {
				t.Errorf("expected a plan that recreates the network, got %q", plantest.FormatNodes(result.Plan))
			}
			if world.getNetworkID(t) == formerNetworkID {
				t.Errorf("expected another network than %s", formerNetworkID)
			}
			if got := world.target.ListDetachedInstallations(); len(got) > 0 {
				t.Errorf("expected every service on the network, got %v off it", got)
			}
			actions := slices.DeleteFunc(world.listActions()[actionCount:], func(action string) bool {
				return strings.HasPrefix(action, "io.cnab.status")
			})
			expectedActions := []string{"upgrade database", "upgrade api"}
			if !slices.Equal(actions, expectedActions) {
				t.Errorf("expected %v, got %v", expectedActions, actions)
			}

			// And nothing is left to change
			nextPlan, err := world.engine.PlanUp(t.Context(), shop, UpOptions{Policy: plan.PolicyOnChange})
			if err != nil {
				t.Fatal(err)
			}
			if len(nextPlan.Nodes) > 0 {
				t.Errorf("expected no change in the next plan, got %s", nextPlan)
			}
		})
	}
}

// The network is not made again under the installations that the command does not name,
// as with docker compose up SERVICE.
func TestUpOneInstallationWithChangedNetwork(t *testing.T) {
	// Given an installed stack, whose network changed
	world := newFakeWorld(t)
	world.setNetworkHash("sha256:one")
	shop := Stack{Manifest: decodeManifest(t, shopManifest)}
	_, err := world.engine.Up(t.Context(), shop, UpOptions{})
	if err != nil {
		t.Fatal(err)
	}
	formerNetworkID := world.getNetworkID(t)
	actionCount := len(world.listActions())
	world.setNetworkHash("sha256:two")

	// When api alone is brought up
	result, err := world.engine.Up(t.Context(), shop, UpOptions{Installations: []string{"api"}})
	if err != nil {
		t.Fatal(err)
	}

	// Then the network stays, with a warning
	expectedActions := []string{"upgrade api"}
	if got := world.listActions()[actionCount:]; !slices.Equal(got, expectedActions) {
		t.Errorf("expected %v, got %v", expectedActions, got)
	}
	if got := world.getNetworkID(t); got != formerNetworkID {
		t.Errorf("expected the network %s to stay, got %s", formerNetworkID, got)
	}
	if got := world.target.ListDetachedInstallations(); len(got) > 0 {
		t.Errorf("expected every service on the network, got %v off it", got)
	}
	warnings := result.Plan.Warnings.Error()
	if !strings.Contains(warnings, "network shop_default: the declaration changed") {
		t.Errorf("expected a warning about the network, got %q", warnings)
	}
	if !strings.Contains(warnings, "database") {
		t.Errorf("expected a warning that names database, got %q", warnings)
	}

	// And an up of the stack makes it again
	_, err = world.engine.Up(t.Context(), shop, UpOptions{Policy: plan.PolicyOnChange})
	if err != nil {
		t.Errorf("expected the up of the stack to succeed, got %v", err)
	}
	if world.getNetworkID(t) == formerNetworkID {
		t.Errorf("expected another network than %s after the up of the stack", formerNetworkID)
	}
}

// The services are detached from the network, it is removed, made again, and the services
// are attached to it. A nemo that is killed leaves any of these states.
func TestUpAfterKillWhileNetworkIsRecreated(t *testing.T) {
	changedNetwork := target.Network{
		Name: "shop_default",
		Hash: "sha256:two",
	}
	tests := []struct {
		name string
		// leaveNetwork does what the killed nemo had done.
		leaveNetwork func(world *fakeWorld)
	}{
		{
			name:         "nothing done",
			leaveNetwork: func(*fakeWorld) {},
		},
		{
			name: "one service detached",
			leaveNetwork: func(world *fakeWorld) {
				world.target.AttachToNetwork("shop_default", newShopAttachment("api"))
			},
		},
		{
			name: "all services detached",
			leaveNetwork: func(world *fakeWorld) {
				world.target.AttachToNetwork("shop_default")
			},
		},
		{
			name: "network removed",
			leaveNetwork: func(world *fakeWorld) {
				world.target.DeleteNetwork("shop_default")
			},
		},
		{
			name: "network created",
			leaveNetwork: func(world *fakeWorld) {
				world.target.DeleteNetwork("shop_default")
				world.target.AddNetwork("shop", changedNetwork)
			},
		},
		{
			name: "one service attached again",
			leaveNetwork: func(world *fakeWorld) {
				world.target.DeleteNetwork("shop_default")
				world.target.AddNetwork("shop", changedNetwork)
				world.target.AttachToNetwork("shop_default", newShopAttachment("api"))
			},
		},
		{
			name: "all services attached again",
			leaveNetwork: func(world *fakeWorld) {
				world.target.AddNetwork("shop", changedNetwork)
			},
		},
	}
	for _, tc := range tests {
		for _, up := range wholeStackUps {
			t.Run(tc.name+"/"+up.name, func(t *testing.T) {
				// Given a stack whose up was killed
				world := newFakeWorld(t)
				world.setNetworkHash("sha256:one")
				shop := Stack{
					Manifest:       decodeManifest(t, shopManifest),
					RecordsBackend: memory.New(nil),
				}
				_, err := world.engine.Up(t.Context(), shop, UpOptions{})
				if err != nil {
					t.Fatal(err)
				}
				world.setNetworkHash("sha256:two")
				tc.leaveNetwork(world)

				// When it is brought up again
				_, err = world.engine.Up(t.Context(), shop, up.options)
				if err != nil {
					t.Fatal(err)
				}

				// Then every service is on the network, and nothing is left to change
				if world.getNetworkID(t) == "" {
					t.Error("expected the network to exist")
				}
				if got := world.target.ListDetachedInstallations(); len(got) > 0 {
					t.Errorf("expected every service on the network, got %v off it", got)
				}
				nextPlan, err := world.engine.PlanUp(t.Context(), shop, UpOptions{Policy: plan.PolicyOnChange})
				if err != nil {
					t.Fatal(err)
				}
				if len(nextPlan.Nodes) > 0 {
					t.Errorf("expected no change in the next plan, got %s", nextPlan)
				}
			})
		}
	}
}

// The network was made again, and the command stopped before it upgraded api: the next
// command upgrades it.
func TestUpAfterStopOnceNetworkIsRecreated(t *testing.T) {
	tests := []struct {
		name          string
		isInterrupted bool
		databaseExit  driver.Exit
	}{
		{
			name:         "failed upgrade",
			databaseExit: driver.Exit{Code: 1},
		},
		{
			name:          "interrupted command",
			isInterrupted: true,
			databaseExit:  driver.Exit{Code: 143},
		},
	}
	for _, tc := range tests {
		for _, up := range wholeStackUps {
			t.Run(tc.name+"/"+up.name, func(t *testing.T) {
				// Given an up that stops at the upgrade of database, on a new network
				world := newFakeWorld(t)
				world.setNetworkHash("sha256:one")
				shop := Stack{
					Manifest:       decodeManifest(t, shopManifest),
					RecordsBackend: memory.New(nil),
				}
				_, err := world.engine.Up(t.Context(), shop, UpOptions{})
				if err != nil {
					t.Fatal(err)
				}
				world.setNetworkHash("sha256:two")
				ctx, interrupt := context.WithCancel(t.Context())
				defer interrupt()
				hasStopped := false
				world.driver.RegisterProgram("registry.example.com/shop/database:16.2.0-installer", func(context.Context, driver.Operation, event.Sink) driver.Exit {
					if !hasStopped {
						hasStopped = true
						if tc.isInterrupted {
							interrupt()
						}
						return tc.databaseExit
					}
					return driver.Exit{Outputs: map[string][]byte{
						"url":    []byte("postgres://shop_database:5432"),
						"status": []byte(`{"status":"Ready"}`),
					}}
				})
				_, err = world.engine.Up(ctx, shop, UpOptions{Policy: plan.PolicyOnChange})
				if err == nil {
					t.Fatal("expected the up to stop")
				}
				if got := world.target.ListDetachedInstallations(); len(got) > 0 {
					t.Errorf("expected every service on the network once stopped, got %v off it", got)
				}
				actionCount := len(world.listActions())

				// When the stack is brought up again
				_, err = world.engine.Up(t.Context(), shop, up.options)
				if err != nil {
					t.Fatal(err)
				}

				// Then api is upgraded
				if got := world.listActions()[actionCount:]; !slices.Contains(got, "upgrade api") {
					t.Errorf("expected upgrade api, got %v", got)
				}
			})
		}
	}
}

func TestUpChangedNetworkUsedByOthers(t *testing.T) {
	// Given a changed network, with a container and a service of another stack on it
	world := newFakeWorld(t)
	world.setNetworkHash("sha256:one")
	shop := Stack{Manifest: decodeManifest(t, shopManifest)}
	_, err := world.engine.Up(t.Context(), shop, UpOptions{})
	if err != nil {
		t.Fatal(err)
	}
	world.setNetworkHash("sha256:two")
	world.target.AttachToNetwork("shop_default",
		newShopAttachment("api"),
		newShopAttachment("database"),
		target.Attachment{Service: "debug-shell"},
		target.Attachment{Stack: "edge", Service: "edge_proxy"},
	)
	callCount := len(world.target.Calls())
	operationCount := len(world.driver.Operations())

	for _, policy := range []plan.Policy{plan.PolicyConverge, plan.PolicyOnChange} {
		t.Run("policy "+string(policy), func(t *testing.T) {
			// When the stack is brought up
			_, err := world.engine.Up(t.Context(), shop, UpOptions{Policy: policy})

			// Then the up names them, and touches nothing
			if !errors.Is(err, errdefs.ErrPrecondition) {
				t.Fatalf("expected ErrPrecondition, got %v", err)
			}
			const expectedError = "used by debug-shell, edge_proxy of stack edge"
			if !strings.Contains(err.Error(), expectedError) {
				t.Errorf("expected the error %q, got %v", expectedError, err)
			}
			if got := world.target.Calls()[callCount:]; len(got) > 0 {
				t.Errorf("expected the target unchanged, got %v", got)
			}
			if got := world.listActions()[operationCount:]; len(got) > 0 {
				t.Errorf("expected no installer run, got %v", got)
			}
		})
	}

	// When they left it, then the up succeeds
	world.target.AttachToNetwork("shop_default", newShopAttachment("api"), newShopAttachment("database"))
	_, err = world.engine.Up(t.Context(), shop, UpOptions{})
	if err != nil {
		t.Fatal(err)
	}
}

// interruptingOrchestrator interrupts the command while it recreates a network, once its
// services are detached.
type interruptingOrchestrator struct {
	*orchestratortest.FakeOrchestrator
	interrupt func()
}

func (o interruptingOrchestrator) RecreateNetwork(ctx context.Context, network target.Network) error {
	o.interrupt()
	if err := ctx.Err(); err != nil {
		o.AttachToNetwork(network.Name)
		return err
	}
	return o.FakeOrchestrator.RecreateNetwork(ctx, network)
}

// An interrupted command finishes the network: the next one upgrades the services.
func TestUpInterruptedWhileNetworkIsRecreated(t *testing.T) {
	// Given a changed network
	world := newFakeWorld(t)
	world.setNetworkHash("sha256:one")
	shop := Stack{Manifest: decodeManifest(t, shopManifest)}
	_, err := world.engine.Up(t.Context(), shop, UpOptions{})
	if err != nil {
		t.Fatal(err)
	}
	world.setNetworkHash("sha256:two")

	// When the up is interrupted
	ctx, interrupt := context.WithCancel(t.Context())
	defer interrupt()
	world.wrapOrchestrator(func(fakeOrchestrator *orchestratortest.FakeOrchestrator) orchestrator.Orchestrator {
		return interruptingOrchestrator{
			FakeOrchestrator: fakeOrchestrator,
			interrupt:        interrupt,
		}
	})
	result, err := world.engine.Up(ctx, shop, UpOptions{})

	// Then the network is done, with every service on it
	if err == nil {
		t.Error("expected an error")
	}
	if got := result.Nodes[0].Status; got != event.Done {
		t.Errorf("expected the network done, got %s", got)
	}
	if got := result.Nodes[1].Status; got != event.Canceled {
		t.Errorf("expected the first upgrade canceled, got %s", got)
	}
	if got := world.target.ListDetachedInstallations(); len(got) > 0 {
		t.Errorf("expected every service on the network, got %v off it", got)
	}

	// And the next plan upgrades the two installations
	world.engine.plugins.Orchestrators = orchestrator.Factories{"swarm": world.target.Open}
	nextPlan, err := world.engine.PlanUp(t.Context(), shop, UpOptions{Policy: plan.PolicyOnChange})
	if err != nil {
		t.Fatal(err)
	}
	if len(nextPlan.Nodes) != 2 {
		t.Errorf("expected two upgrades in the next plan, got %s", nextPlan)
	}
}

// joiningServiceOrchestrator has a service of another stack join the network right
// before it is recreated, after nemo inspected it.
type joiningServiceOrchestrator struct {
	*orchestratortest.FakeOrchestrator
}

func (o joiningServiceOrchestrator) RecreateNetwork(ctx context.Context, network target.Network) error {
	o.AttachToNetwork(network.Name,
		newShopAttachment("database"),
		newShopAttachment("api"),
		target.Attachment{Stack: "edge", Service: "edge_proxy"},
	)
	return o.FakeOrchestrator.RecreateNetwork(ctx, network)
}

func TestUpNetworkThatTargetRefusesToRecreate(t *testing.T) {
	world := newFakeWorld(t)
	world.setNetworkHash("sha256:one")
	shop := Stack{Manifest: decodeManifest(t, shopManifest)}
	_, err := world.engine.Up(t.Context(), shop, UpOptions{})
	if err != nil {
		t.Fatal(err)
	}
	formerNetworkID := world.getNetworkID(t)
	world.setNetworkHash("sha256:two")
	world.wrapOrchestrator(func(fakeOrchestrator *orchestratortest.FakeOrchestrator) orchestrator.Orchestrator {
		return joiningServiceOrchestrator{fakeOrchestrator}
	})

	_, err = world.engine.Up(t.Context(), shop, UpOptions{})
	if !errors.Is(err, errdefs.ErrConflict) {
		t.Fatalf("expected ErrConflict, got %v", err)
	}
	const expectedError = "network shop_default has active endpoints (edge_proxy)"
	if !strings.Contains(err.Error(), expectedError) {
		t.Errorf("expected the error of the target %q, got %v", expectedError, err)
	}
	if got := world.target.ListDetachedInstallations(); len(got) > 0 {
		t.Errorf("expected every service on the network, got %v off it", got)
	}
	if got := world.getNetworkID(t); got != formerNetworkID {
		t.Errorf("expected the network %s to stay, got %s", formerNetworkID, got)
	}
}

func TestUpAndDownOneInstallationKeepNetwork(t *testing.T) {
	world := newFakeWorld(t)
	shop := Stack{Manifest: decodeManifest(t, shopManifest)}
	_, err := world.engine.Up(t.Context(), shop, UpOptions{})
	if err != nil {
		t.Fatal(err)
	}

	_, err = world.engine.Up(t.Context(), shop, UpOptions{Installations: []string{"api"}})
	if err != nil {
		t.Fatal(err)
	}
	expectedActions := []string{"upgrade api"}
	if got := world.listActions()[2:]; !slices.Equal(got, expectedActions) {
		t.Errorf("expected %v, got %v", expectedActions, got)
	}

	_, err = world.engine.Down(t.Context(), shop, DownOptions{Installations: []string{"api"}})
	if err != nil {
		t.Fatal(err)
	}
	if got := world.target.ListDetachedInstallations(); len(got) > 0 {
		t.Errorf("expected database on the network, got %v off it", got)
	}
	if !world.target.HasNetwork("shop_default") {
		t.Errorf("expected the network to stay, got the calls %v", world.target.Calls())
	}
}
