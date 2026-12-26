package planinput_test

import (
	"encoding/json"
	"testing"

	"github.com/sntns/nemo/next/internal/images"
	"github.com/sntns/nemo/next/internal/inputs"
	"github.com/sntns/nemo/next/internal/load"
	"github.com/sntns/nemo/next/internal/planinput"
	"github.com/sntns/nemo/next/internal/planner"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/manifest"
	"github.com/sntns/nemo/next/pkg/orchestrator/orchestratortest"
	"github.com/sntns/nemo/next/pkg/plan"
	"github.com/sntns/nemo/next/pkg/records"
	"github.com/sntns/nemo/next/pkg/source"
	"github.com/sntns/nemo/next/pkg/target"
)

// apiBundleJSON is a bundle that drives a Docker, takes back its own output state, and
// takes the output url of the installation it depends on.
const apiBundleJSON = `{"schemaVersion": "1.2.0", "name": "api", "version": "1.4.0",
	"invocationImages": [{"imageType": "docker", "image": "registry.example.com/shop/api:1.4.0-installer"}],
	"requiredExtensions": ["io.cnab.docker"],
	"definitions": {"text": {"type": "string"}, "secret": {"type": "string", "writeOnly": true}},
	"parameters": {
		"password": {"definition": "secret", "destination": {"env": "PASSWORD"}},
		"state": {"definition": "text", "destination": {"path": "/state"}},
		"db-url": {"definition": "text", "destination": {"env": "DB_URL"}}},
	"credentials": {"token": {"env": "TOKEN", "required": true}},
	"outputs": {"state": {"definition": "text", "path": "/cnab/app/outputs/state"}},
	"custom": {
		"io.cnab.docker": {},
		"io.cnab.dependencies": {"requires": {"db": {"bundle": "registry.example.com/shop/database"}}},
		"io.cnab.parameter-sources": {
			"state": {"priority": ["output"], "sources": {"output": {"name": "state"}}},
			"db-url": {"priority": ["dependencies.output"], "sources": {"dependencies.output": {"dependency": "db", "name": "url"}}}}}}`

const networkNodeID = "network:shop_default"

var (
	thisTarget   = target.Identity{Kind: "swarm", ID: "k2x9"}
	stackNetwork = target.Network{Name: "shop_default", Hash: "sha256:4e"}
)

// networkRenderer renders any bundle on the network of the stack.
type networkRenderer struct{}

func (networkRenderer) Render(load.RenderRequest) (load.BundleResources, error) {
	return load.BundleResources{Networks: []target.Network{stackNetwork}}, nil
}

// testStack is the stack shop on a fake target. Its manifest lists database, which is
// not read, and api. api and web are installed.
type testStack struct {
	builder         planinput.Builder
	target          *orchestratortest.FakeTarget
	stackRecords    *records.StackRecords
	manifestBundles load.ManifestBundles
	// sourceError is what the reading of any source of an input returns.
	sourceError error
}

func newTestStack(t *testing.T) *testStack {
	t.Helper()
	apiBundle, err := load.DecodeBundle("docker://registry.example.com/shop/api:1.4.0", "registry.example.com/shop/api", "sha256:aa", []byte(apiBundleJSON))
	if err != nil {
		t.Fatal(err)
	}
	renderedAPIBundle := load.RenderedBundle{
		Bundle:          apiBundle,
		BundleResources: load.BundleResources{Networks: []target.Network{stackNetwork}},
	}
	dependencies := map[string]string{"db": "database"}

	shopManifest := &manifest.Manifest{
		Name:   "shop",
		Remote: "docker://registry.example.com/shop/{{.Component}}:{{.Version}}",
		Installations: []manifest.Installation{
			{Name: "database"},
			{
				Name:       "api",
				Parameters: map[string]manifest.Value{"password": manifest.NewLiteralValue("hunter2")},
				Credentials: []manifest.Credential{
					{
						Name:   "token",
						Source: manifest.Source{Key: "env", Value: "TOKEN"},
					},
				},
			},
		},
	}

	lastRun := records.Run{
		ID:     "01RUN",
		Action: "install",
		Status: records.Succeeded,
		Target: thisTarget,
	}
	stack := &testStack{
		target: orchestratortest.NewFakeTarget(thisTarget),
		stackRecords: &records.StackRecords{
			Bundles: map[string]json.RawMessage{"sha256:aa": []byte(apiBundleJSON)},
			Installations: map[string]*records.Installation{
				"api": {
					Bundle:         apiBundle.ToRecord(),
					Runs:           []records.Run{lastRun},
					LastAppliedRun: lastRun,
					Installed:      true,
					Dependencies:   dependencies,
					Inputs: records.Inputs{
						Parameters:  map[string]records.InputValue{"password": {Digest: "aa"}},
						Credentials: map[string]records.InputValue{"token": {Digest: "bb"}},
					},
				},
				"web": {
					Bundle:         apiBundle.ToRecord(),
					Runs:           []records.Run{lastRun},
					LastAppliedRun: lastRun,
					Installed:      true,
					Dependencies:   dependencies,
				},
			},
		},
		manifestBundles: load.ManifestBundles{
			Bundles: map[string]load.RenderedBundle{"api": renderedAPIBundle},
			Installations: map[string]load.Installation{
				"api": {
					ManifestInstallation: shopManifest.Installations[1],
					Bundle:               renderedAPIBundle,
					Dependencies:         dependencies,
				},
			},
		},
	}
	stack.builder = planinput.Builder{
		Manifest:         shopManifest,
		TargetID:         thisTarget,
		InstallerSupport: planner.InstallerSupport{Docker: true, BuiltByNemo: true},
		NetworkManager:   stack.target.OpenStack("shop"),
		VolumeManager:    stack.target.OpenStack("shop"),
		ImageRemover:     stack.target.OpenStack("shop"),
		ImageLoader:      images.Loader{},
		BundleLoader: load.BundleLoader{
			Manifest: shopManifest,
			Renderer: networkRenderer{},
			Events:   event.Discard,
		},
		InputResolver: inputs.Resolver{
			Manifest: shopManifest,
			Sources: source.Func(func(_, _ string) (string, error) {
				return "t0k3n", stack.sourceError
			}),
		},
		Events: event.Discard,
	}
	return stack
}

func (stack *testStack) buildUpInput(t *testing.T, installationNames ...string) planner.Input {
	t.Helper()
	request := plan.Request{Direction: plan.DirectionUp, Installations: installationNames}
	input, _, err := stack.builder.BuildUpInput(t.Context(), request, stack.stackRecords, stack.manifestBundles)
	if err != nil {
		t.Fatal(err)
	}
	return input
}

func (stack *testStack) buildDownInput(t *testing.T, request plan.Request) planner.Input {
	t.Helper()
	request.Direction = plan.DirectionDown
	input, _, err := stack.builder.BuildDownInput(t.Context(), request, stack.stackRecords)
	if err != nil {
		t.Fatal(err)
	}
	return input
}

// addNetwork adds the network of the stack to the target, as the last runs of api and
// web used it. It returns the ID that the target gives it.
func (stack *testStack) addNetwork(t *testing.T, network target.Network) string {
	t.Helper()
	stack.target.AddNetwork("shop", network)
	inspections, err := stack.builder.NetworkManager.InspectNetworks(t.Context(), []target.Network{network})
	if err != nil {
		t.Fatal(err)
	}
	for _, installationName := range []string{"api", "web"} {
		stack.stackRecords.Installations[installationName].Inputs.ObjectIDs = map[string]string{networkNodeID: inspections[0].ID}
	}
	return inspections[0].ID
}

// removeAPIInputs has the manifest give nothing to api.
func (stack *testStack) removeAPIInputs() {
	api := &stack.builder.Manifest.Installations[1]
	api.Parameters = nil
	api.Credentials = nil
	installation := stack.manifestBundles.Installations["api"]
	installation.ManifestInstallation = *api
	stack.manifestBundles.Installations["api"] = installation
}
