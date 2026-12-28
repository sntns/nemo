package apply_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sntns/nemo/next/internal/apply"
	"github.com/sntns/nemo/next/internal/bus"
	"github.com/sntns/nemo/next/internal/inputs"
	"github.com/sntns/nemo/next/internal/load"
	"github.com/sntns/nemo/next/internal/operation"
	"github.com/sntns/nemo/next/internal/runner"
	"github.com/sntns/nemo/next/internal/store"
	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/driver/drivertest"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/manifest"
	"github.com/sntns/nemo/next/pkg/orchestrator/orchestratortest"
	"github.com/sntns/nemo/next/pkg/plan"
	"github.com/sntns/nemo/next/pkg/records"
	"github.com/sntns/nemo/next/pkg/records/memory"
	"github.com/sntns/nemo/next/pkg/source"
	"github.com/sntns/nemo/next/pkg/target"
)

const (
	installerImageName = "registry.example.com/shop/api:1.4.0-installer"

	apiJSON = `{
		"schemaVersion": "1.2.0", "name": "api", "version": "1.4.0",
		"invocationImages": [{"imageType": "docker", "image": "registry.example.com/shop/api:1.4.0-installer"}]
	}`
	// apiWithTokenJSON requires a credential.
	apiWithTokenJSON = `{
		"schemaVersion": "1.2.0", "name": "api", "version": "1.4.0",
		"invocationImages": [{"imageType": "docker", "image": "registry.example.com/shop/api:1.4.0-installer"}],
		"credentials": {"token": {"env": "TOKEN", "required": true}}
	}`
)

var testTargetID = records.TargetID{Kind: "swarm", ID: "k2x9"}

// remoteStore is a store across a network: a call whose context is canceled
// fails.
type remoteStore struct {
	*memory.Store
	// mustFail, if it is given, says which writes fail. The first write is 1.
	mustFail   func(writeNumber int) bool
	writeCount int
}

func (b *remoteStore) Put(ctx context.Context, document []byte) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	b.writeCount++
	if b.mustFail != nil && b.mustFail(b.writeCount) {
		return errors.New("connection reset by peer")
	}
	return b.Store.Put(ctx, document)
}

// testStack is the stack shop, with one installation, api, and an Applier that acts
// on fakes.
type testStack struct {
	applier      apply.Applier
	recordsStore *remoteStore
	fakeDriver   *drivertest.FakeDriver
	fakeTarget   *orchestratortest.FakeTarget
	events       *event.Recorder
}

func newTestStack(t *testing.T) *testStack {
	t.Helper()
	recordsStore := &remoteStore{Store: memory.New(nil)}
	fakeDriver := drivertest.NewFakeDriver()
	fakeTarget := orchestratortest.NewFakeTarget(testTargetID)
	fakeOrchestrator := fakeTarget.OpenStack("shop")
	events := &event.Recorder{}
	eventBus := bus.New(events, "shop", "up", time.Now)
	shopManifest := &manifest.Manifest{
		Name:          "shop",
		Installations: []manifest.Installation{{Name: "api"}},
	}
	return &testStack{
		applier: apply.Applier{
			TargetID:       testTargetID,
			IsDockerTarget: true,
			NetworkManager: fakeOrchestrator,
			VolumeManager:  fakeOrchestrator,
			ImageRemover:   fakeOrchestrator,
			Recorder:       store.NewRecorder(store.NewStackRecordsStore(recordsStore, "shop", "nemo test", nil), nil, 10, time.Now),
			Runner:         runner.Runner{Driver: fakeDriver, Events: eventBus},
			Events:         eventBus,
			InputResolver: inputs.Resolver{
				Manifest: shopManifest,
				Sources:  source.Func(func(_, _ string) (string, error) { return "", nil }),
			},
			OperationBuilder: operation.Builder{
				Manifest: shopManifest,
				TargetID: testTargetID,
				Events:   eventBus,
				NewRunID: func() string { return "01RUN" },
				Access:   func() (target.Access, error) { return target.Access{}, nil },
			},
			User: "a test",
			Now:  time.Now,
		},
		recordsStore: recordsStore,
		fakeDriver:   fakeDriver,
		fakeTarget:   fakeTarget,
		events:       events,
	}
}

// newBundle returns the bundle of api, whose installer runs from this image of the
// fake driver.
func newBundle(t *testing.T, bundleJSON, installerImage string) load.RenderedBundle {
	t.Helper()
	bundle, err := load.DecodeBundle("docker://registry.example.com/shop/api:1.4.0", "registry.example.com/shop/api", "sha256:aa", []byte(bundleJSON))
	if err != nil {
		t.Fatal(err)
	}
	bundle.Images = map[string]string{installerImageName: installerImage}
	return load.RenderedBundle{Bundle: bundle}
}

// newManifestBundles returns what the manifest lists: api, with this bundle.
func newManifestBundles(bundle load.RenderedBundle, credentials ...manifest.Credential) load.ManifestBundles {
	return load.ManifestBundles{
		Bundles: map[string]load.RenderedBundle{"api": bundle},
		Installations: map[string]load.Installation{
			"api": {
				ManifestInstallation: manifest.Installation{Name: "api", Credentials: credentials},
				Bundle:               bundle,
			},
		},
	}
}

// newBundlesWithNetwork returns what the manifest lists: api, whose bundle declares
// the network shop_default.
func newBundlesWithNetwork(t *testing.T) load.ManifestBundles {
	t.Helper()
	bundle := newBundle(t, apiJSON, drivertest.SucceedImage)
	bundle.Networks = []target.Network{{Name: "shop_default", Hash: "sha256:4e"}}
	return newManifestBundles(bundle)
}

func newUpPlan(nodes ...plan.Node) *plan.Plan {
	return &plan.Plan{
		Stack:   "shop",
		Request: plan.Request{Direction: plan.DirectionUp},
		Nodes:   nodes,
	}
}

func newAPINode(action plan.Action) plan.Node {
	return plan.Node{
		ID:     "installation:api",
		Kind:   plan.KindInstallation,
		Name:   "api",
		Action: action,
	}
}

func newNetworkNode(action plan.Action) plan.Node {
	return plan.Node{
		ID:     "network:shop_default",
		Kind:   plan.KindNetwork,
		Name:   "shop_default",
		Action: action,
	}
}

// recordInstallation records api as it is before the command.
func (s *testStack) recordInstallation(t *testing.T, installation records.Installation) {
	t.Helper()
	err := s.applier.Recorder.Update(t.Context(), func(stackRecords *records.StackRecords) {
		stackRecords.Installations["api"] = &installation
	})
	if err != nil {
		t.Fatal(err)
	}
}

func (s *testStack) hasWarning(text string) bool {
	return slices.ContainsFunc(s.events.Events(), func(emittedEvent event.Event) bool {
		return emittedEvent.Kind == event.Warning && strings.Contains(emittedEvent.Text, text)
	})
}

// cancelingDriver cancels the command right after an installer started.
type cancelingDriver struct {
	driver.Driver
	cancel context.CancelFunc
}

func (d cancelingDriver) Start(ctx context.Context, operation driver.Operation) error {
	defer d.cancel()
	return d.Driver.Start(ctx, operation)
}
