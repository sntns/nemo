package engine

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-containerregistry/pkg/authn"

	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/orchestrator"
	"github.com/sntns/nemo/next/pkg/orchestrator/orchestratortest"
	"github.com/sntns/nemo/next/pkg/plugin"
	"github.com/sntns/nemo/next/pkg/records/memory"
	"github.com/sntns/nemo/next/pkg/target"
)

// unclosableDriver is a driver whose connection does not close.
type unclosableDriver struct {
	driver.Driver
}

func (unclosableDriver) Close() error {
	return errors.New("the connection is broken")
}

// The up did all it had to do: it succeeds, with a warning.
func TestUpDriverThatDoesNotClose(t *testing.T) {
	world := newFakeWorld(t)
	world.engine.plugins.Drivers = driver.Factories{
		"docker": func(plugin.Config) (driver.Driver, error) {
			return unclosableDriver{world.driver}, nil
		},
	}
	shop := Stack{
		Manifest:       decodeManifest(t, shopManifest),
		RecordsBackend: memory.New(nil),
	}

	_, err := world.engine.Up(t.Context(), shop, UpOptions{})
	if err != nil {
		t.Fatal(err)
	}
	hasWarning := slices.ContainsFunc(world.events.Events(), func(emittedEvent event.Event) bool {
		return emittedEvent.Kind == event.Warning && strings.Contains(emittedEvent.Text, "the connection is broken")
	})
	if !hasWarning {
		t.Fatalf("expected a warning, got %+v", world.events.Events())
	}
}

// fakeKeychain has the same login for every registry.
type fakeKeychain struct {
	userName string
}

func (k fakeKeychain) Resolve(authn.Resource) (authn.Authenticator, error) {
	return &authn.Basic{
		Username: k.userName,
		Password: "r3gistry",
	}, nil
}

// The driver and gill log in to the registries with the keychain of the caller, and not
// with the docker login of this machine.
func TestUpWithKeychain(t *testing.T) {
	world := newFakeWorld(t)
	world.bundles.pushBundle(t, "database", "16.2.0", decodeBundleDocument(t, `{
		"definitions": {
			"secret": {"type": "string", "writeOnly": true}
		},
		"parameters": {
			"nemo-registry-auth": {
				"definition": "secret",
				"destination": {"path": "/auth"}
			}
		}
	}`))
	keychain := fakeKeychain{userName: "ci"}
	world.engine.plugins.Keychain = keychain
	var driverKeychain authn.Keychain
	world.engine.plugins.Drivers = driver.Factories{
		"docker": func(config plugin.Config) (driver.Driver, error) {
			driverKeychain = config.Keychain
			return world.driver.Open(config)
		},
	}

	_, err := world.engine.Up(t.Context(), Stack{Manifest: decodeManifest(t, manifestWithoutAPI)}, UpOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if driverKeychain != keychain {
		t.Errorf("expected the driver to have the keychain %v, got %v", keychain, driverKeychain)
	}
	registryAuth := string(world.driver.Operations()[0].Files["/auth"])
	const expectedLogin = `"registry.example.com":{"username":"ci"`
	if !strings.Contains(registryAuth, expectedLogin) {
		t.Errorf("expected gill to have the login %s, got %s", expectedLogin, registryAuth)
	}
}

// gillOrchestrator notes which image of gill it has when its volumes are listed.
type gillOrchestrator struct {
	*orchestratortest.FakeOrchestrator
	recordGillImage func()
}

func (o gillOrchestrator) ListVolumes(ctx context.Context) ([]target.VolumeSummary, error) {
	o.recordGillImage()
	return o.FakeOrchestrator.ListVolumes(ctx)
}

// An orchestrator removes the volumes of the nodes that it does not reach with gill. A
// second down may remove them, when nothing is installed any more.
func TestDownGillImageOfOrchestrator(t *testing.T) {
	world := newFakeWorld(t)
	var gillImages []string
	world.engine.plugins.Orchestrators["swarm"] = func(config plugin.Config) (orchestrator.Orchestrator, error) {
		return gillOrchestrator{
			FakeOrchestrator: world.target.OpenStack(config.Stack),
			recordGillImage: func() {
				gillImages = append(gillImages, config.GetGillImage())
			},
		}, nil
	}
	shop := Stack{
		Manifest:       decodeManifest(t, shopManifest),
		RecordsBackend: memory.New(nil),
	}
	_, err := world.engine.Up(t.Context(), shop, UpOptions{})
	if err != nil {
		t.Fatal(err)
	}
	_, err = world.engine.Down(t.Context(), shop, DownOptions{})
	if err != nil {
		t.Fatal(err)
	}

	_, err = world.engine.Down(t.Context(), shop, DownOptions{RemoveVolumes: true})
	if err != nil {
		t.Fatal(err)
	}
	expectedImages := []string{"registry.example.com/shop/api:1.4.0-installer"}
	if !slices.Equal(gillImages, expectedImages) {
		t.Errorf("expected the images of gill %v, got %v", expectedImages, gillImages)
	}
}
