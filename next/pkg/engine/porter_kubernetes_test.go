package engine

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sntns/nemo/next/internal/kubesim"
	"github.com/sntns/nemo/next/internal/load"
	"github.com/sntns/nemo/next/pkg/bundle"
	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/driver/kubernetes"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/orchestrator"
	"github.com/sntns/nemo/next/pkg/orchestrator/orchestratortest"
	"github.com/sntns/nemo/next/pkg/plugin"
	"github.com/sntns/nemo/next/pkg/records"
	"github.com/sntns/nemo/next/pkg/records/file"
	"github.com/sntns/nemo/next/pkg/records/memory"
	"github.com/sntns/nemo/next/pkg/source"
)

// legacyBundle is a bundle as Porter writes it. tfvars is a file. porter-state is an
// output that the next run gets back as a parameter.
const legacyBundle = `{
	"schemaVersion": "1.2.0",
	"name": "legacy",
	"version": "1.0.0",
	"invocationImages": [
		{
			"imageType": "docker",
			"image": "registry.example.com/shop/legacy:1.0.0-installer",
			"contentDigest": "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		}
	],
	"definitions": {
		"string": {"type": "string"},
		"file": {"type": "string", "contentEncoding": "base64"},
		"porter-state": {"type": "string", "contentEncoding": "base64", "$comment": "porter-internal"}
	},
	"parameters": {
		"region": {
			"definition": "string",
			"destination": {"env": "REGION"}
		},
		"tfvars": {
			"definition": "file",
			"destination": {"path": "/cnab/app/tfvars"}
		},
		"porter-state": {
			"definition": "porter-state",
			"destination": {"path": "/porter/state.tgz"}
		}
	},
	"outputs": {
		"porter-state": {
			"definition": "porter-state",
			"path": "/cnab/app/outputs/porter-state"
		},
		"url": {
			"definition": "string",
			"path": "/cnab/app/outputs/url",
			"applyTo": ["install", "upgrade"]
		}
	},
	"custom": {
		"io.cnab.parameter-sources": {
			"porter-state": {
				"priority": ["output"],
				"sources": {
					"output": {"name": "porter-state"}
				}
			}
		}
	}
}`

const manifestWithLegacy = `
schemaVersion: 1
name: shop
target:
  orchestrator: compose
  host: tcp://vm1:2376
installer:
  driver: kubernetes
  kubernetes:
    namespace: nemo
    gracePeriod: 1s
installations:
  - name: legacy
    bundle:
      repository: registry.example.com/shop/legacy
      version: 1.0.0
    parameters:
      region: gra
      tfvars: %s
`

const manifestWithoutLegacy = `
schemaVersion: 1
name: shop
target:
  orchestrator: compose
  host: tcp://vm1:2376
installer:
  driver: kubernetes
  kubernetes:
    namespace: nemo
remote: docker://registry.example.com/shop/{{.Component}}:{{.Version}}
installations: []
`

// fakePorter is what the runtime of Porter does in the installer: it decodes its files,
// which it gets in base64, and writes its state as it is.
type fakePorter struct {
	mutex          sync.Mutex
	expectedTfvars []byte
	// lastState is what the last run wrote, or nil before the first one.
	lastState []byte
	// runs are the actions that ran, each with what was wrong in its files.
	runs []string
}

func (p *fakePorter) run(_ context.Context, process *kubesim.Process) int {
	p.mutex.Lock()
	defer p.mutex.Unlock()
	run := process.Env["CNAB_ACTION"]

	tfvars, err := base64.StdEncoding.DecodeString(string(process.Files["/cnab/app/tfvars"]))
	if err != nil {
		run += ", tfvars not in base64"
	} else if !bytes.Equal(tfvars, p.expectedTfvars) {
		run += ", other tfvars"
	}

	encodedState, hasState := process.Files["/porter/state.tgz"]
	if hasState && p.lastState == nil {
		run += ", state before the first run"
	}
	if !hasState && p.lastState != nil {
		run += ", no state"
	}
	if hasState && p.lastState != nil {
		state, err := base64.StdEncoding.DecodeString(string(encodedState))
		if err != nil {
			run += ", state not in base64"
		} else if !bytes.Equal(state, p.lastState) {
			run += ", other state"
		}
	}
	p.runs = append(p.runs, run)

	newState := make([]byte, 600<<10)
	_, _ = rand.Read(newState)
	p.lastState = newState
	process.WriteOutput("/cnab/app/outputs/porter-state", newState)
	process.WriteOutput("/cnab/app/outputs/url", []byte("https://legacy.example.com"))
	return 0
}

// newPorterEngine returns an engine that runs the installer of legacy in a cluster, with
// this runtime.
func newPorterEngine(t *testing.T, porter *fakePorter) *Engine {
	t.Helper()
	const bundleAddress = "docker://registry.example.com/shop/legacy:1.0.0"
	const bundleRepository = "registry.example.com/shop/legacy"
	bundleDigest := "sha256:" + strings.Repeat("c", 64)
	decodedBundle, err := load.DecodeBundle(bundleAddress, bundleRepository, bundleDigest, []byte(legacyBundle))
	if err != nil {
		t.Fatal(err)
	}
	registry := &fakeRegistry{
		bundles: map[string]load.Bundle{bundleAddress: decodedBundle},
		digests: map[string]bundle.PulledBundle{
			bundleRepository + "@" + bundleDigest: {
				Address: bundleAddress,
				Digest:  bundleDigest,
				JSON:    []byte(legacyBundle),
			},
		},
	}
	cluster := kubesim.New(t)
	cluster.RegisterProgram("registry.example.com/shop/legacy:1.0.0-installer", porter.run)
	fakeTarget := orchestratortest.NewFakeTarget(records.TargetID{Kind: "compose", ID: "engine-1"})
	engine, err := New(
		WithPlugins(Plugins{
			Drivers: driver.Factories{
				kubernetes.Name: func(config plugin.Config) (driver.Driver, error) {
					return kubernetes.New(config,
						kubernetes.WithClient(cluster.Client),
						kubernetes.WithPodLogOpener(cluster.Logs),
						kubernetes.WithPollInterval(5*time.Millisecond),
					)
				},
			},
			Bundles:       bundle.NewStaticFactory(registry),
			ValueStore:    &source.HostStore{},
			Orchestrators: orchestrator.Factories{"compose": fakeTarget.Open},
			Records:       records.BackendFactories{file.Scheme: file.Open},
		}),
		WithHome(t.TempDir()),
		WithEvents(event.Discard),
	)
	if err != nil {
		t.Fatal(err)
	}
	return engine
}

func TestPorterBundleOnKubernetesDriver(t *testing.T) {
	// Given the bundle of a Porter, with a large file
	tfvars := bytes.Repeat([]byte("region = \"gra\"\n"), 12<<10)
	tfvarsFile := filepath.Join(t.TempDir(), "prod.tfvars")
	err := os.WriteFile(tfvarsFile, tfvars, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	porter := &fakePorter{expectedTfvars: tfvars}
	engine := newPorterEngine(t, porter)
	shop := Stack{Manifest: decodeManifest(t, fmt.Sprintf(manifestWithLegacy, "{path: "+tfvarsFile+"}"))}

	// When it is installed, upgraded and removed from the manifest
	_, err = engine.Up(t.Context(), shop, UpOptions{})
	if err != nil {
		t.Fatal(err)
	}
	_, err = engine.Up(t.Context(), shop, UpOptions{})
	if err != nil {
		t.Fatal(err)
	}
	stackRecords, _, err := engine.GetRecords(t.Context(), shop)
	if err != nil {
		t.Fatal(err)
	}
	_, err = engine.Up(t.Context(), Stack{Manifest: decodeManifest(t, manifestWithoutLegacy)}, UpOptions{})
	if err != nil {
		t.Fatal(err)
	}

	// Then the records had its state, and each run got its files right
	legacy := stackRecords.Installations["legacy"]
	if !legacy.Installed {
		t.Errorf("expected legacy installed, got %+v", legacy)
	}
	if legacy.Outputs["porter-state"].Value == nil {
		t.Errorf("expected the output porter-state recorded, got %+v", legacy.Outputs)
	}
	expectedRuns := []string{"install", "upgrade", "uninstall"}
	if !slices.Equal(porter.runs, expectedRuns) {
		t.Errorf("expected the runs %q, got %q", expectedRuns, porter.runs)
	}
}

// Terraform saves no records of an apply that is killed. The next apply has only what the
// run left in the cluster: its Job has the key of its outputs.
func TestPorterStateAfterKilledFirstApply(t *testing.T) {
	// Given a first up that was killed before it recorded the end of the install
	porter := &fakePorter{expectedTfvars: []byte("x")}
	engine := newPorterEngine(t, porter)
	shopManifest := decodeManifest(t, fmt.Sprintf(manifestWithLegacy, "x"))
	killingBackend := faultyBackend{
		Backend: memory.New(nil),
		command: &faultyCommand{faultyWriteNumber: 4, fault: killedBeforeWrite},
	}
	killedShop := Stack{
		Manifest:       shopManifest,
		RecordsBackend: killingBackend,
	}
	_, err := engine.Up(t.Context(), killedShop, UpOptions{})
	if err == nil {
		t.Fatal("expected the first up to be killed")
	}

	// When the next up has no records
	shop := Stack{
		Manifest:       shopManifest,
		RecordsBackend: memory.New(nil),
	}
	result, err := engine.Up(t.Context(), shop, UpOptions{})
	if err != nil {
		t.Fatal(err)
	}

	// Then it upgrades from the state of the install, and says so
	expectedRuns := []string{"install", "upgrade"}
	if !slices.Equal(porter.runs, expectedRuns) {
		t.Errorf("expected the runs %q, got %q", expectedRuns, porter.runs)
	}
	planDiagnostics := strings.Join(listDiagnosticTexts(result.Plan), "\n")
	const expectedDiagnostic = "succeeded while nemo was not running, but is recorded as failed because its parameters and credentials are not in the records"
	if !strings.Contains(planDiagnostics, expectedDiagnostic) {
		t.Errorf("expected the plan to say %q, got %q", expectedDiagnostic, planDiagnostics)
	}
	if strings.Contains(planDiagnostics, "lost") {
		t.Errorf("expected no lost output, got %q", planDiagnostics)
	}
}
