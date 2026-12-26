package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/sntns/nemo/next/internal/load"
	"github.com/sntns/nemo/next/pkg/bundle"
	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/records"
)

// keeperManifestFormat is the manifest of a stack with the bundle keeper. Its %s is the
// version of the bundle.
const keeperManifestFormat = `
schemaVersion: 1
name: shop
target:
  orchestrator: swarm
remote: docker://registry.example.com/shop/{{.Component}}:{{.Version}}
installations:
  - name: keeper
    bundle:
      version: %s
    parameters:
      size: small
`

func newKeeperStack(t *testing.T, version string, backend records.Backend) Stack {
	t.Helper()
	return Stack{
		Manifest:       decodeManifest(t, fmt.Sprintf(keeperManifestFormat, version)),
		RecordsBackend: backend,
	}
}

// keeperWorld has the bundle keeper, which nemo did not build. The state of keeper is an
// output that nemo gives back to its next run, as the porter-state of a Porter bundle.
// A nemo that loses this output starts a run from an old state.
type keeperWorld struct {
	*fakeWorld
	// lastSerial is the number of the last state that a run wrote: 2 for "serial-2".
	lastSerial int
	// startStates has the state that each run started from.
	startStates []string
	// staleRuns has the runs that started from another state than the last one.
	staleRuns []string
}

func newKeeperWorld(t *testing.T) *keeperWorld {
	t.Helper()
	world := &keeperWorld{fakeWorld: newFakeWorld(t)}
	for _, version := range []string{"1.0.0", "2.0.0"} {
		pushForeignBundle(t, world.fakeWorld, "keeper", version, newKeeperDocument())
		world.driver.RegisterProgram("registry.example.com/shop/keeper:"+version+"-installer", world.runInstaller)
	}
	return world
}

func newKeeperDocument() map[string]any {
	return map[string]any{
		"definitions": map[string]any{
			"text": map[string]any{"type": "string"},
		},
		"parameters": map[string]any{
			"tfstate": map[string]any{
				"definition":  "text",
				"destination": map[string]any{"env": "TFSTATE"},
			},
			"size": map[string]any{
				"definition":  "text",
				"destination": map[string]any{"env": "SIZE"},
			},
		},
		"actions": map[string]any{
			"compact": map[string]any{"modifies": true},
		},
		"outputs": map[string]any{
			"tfstate": map[string]any{
				"definition": "text",
				"path":       "/cnab/app/outputs/tfstate",
			},
		},
		"custom": map[string]any{
			"io.cnab.parameter-sources": map[string]any{
				"tfstate": map[string]any{
					"priority": []any{"output"},
					"sources": map[string]any{
						"output": map[string]any{"name": "tfstate"},
					},
				},
			},
		},
	}
}

// runInstaller does what the installer of keeper does, for every action.
func (w *keeperWorld) runInstaller(_ context.Context, operation driver.Operation, _ event.Sink) driver.Exit {
	givenState := operation.Environment["TFSTATE"]
	lastState := ""
	if w.lastSerial > 0 {
		lastState = fmt.Sprintf("serial-%d", w.lastSerial)
	}
	w.startStates = append(w.startStates, operation.Action+" from "+givenState)
	if givenState != lastState {
		w.staleRuns = append(w.staleRuns, fmt.Sprintf("%s started from %q, the last state is %q", operation.Action, givenState, lastState))
	}
	return driver.Exit{Outputs: w.writeState()}
}

// addKilledRun adds the run object of a run of keeper that a killed nemo started. The run
// succeeded: only its run object has the new state.
func (w *keeperWorld) addKilledRun(runID, action string) {
	w.driver.AddRunObject(driver.RunObject{
		RunReference: driver.RunReference{
			Stack:        "shop",
			Installation: "keeper",
			RunID:        runID,
			Target:       testTargetID,
		},
		Action:   action,
		Modifies: true,
		State:    driver.StateExited,
	}, driver.Exit{Outputs: w.writeState()})
}

// writeState returns the outputs of a run that wrote a new state.
func (w *keeperWorld) writeState() map[string][]byte {
	w.lastSerial++
	return map[string][]byte{"tfstate": fmt.Appendf(nil, "serial-%d", w.lastSerial)}
}

// pushForeignBundle pushes a bundle that nemo did not build.
func pushForeignBundle(t *testing.T, world *fakeWorld, name, version string, document map[string]any) {
	t.Helper()
	world.bundles.pushBundle(t, name, version, document)
	address := "docker://registry.example.com/shop/" + name + ":" + version
	repository := world.bundles.bundles[address].Repository
	delete(world.bundles.digests, repository+"@"+world.bundles.bundles[address].Digest)

	// pushBundle has added the extensions of a bundle that nemo built.
	custom := document["custom"].(map[string]any)
	delete(custom, "io.nemo.contract")
	delete(custom, "io.nemo.compose")

	data := encodeJSON(t, document)
	foreignBundle, err := load.DecodeBundle(address, repository, computeDigest(data), data)
	if err != nil {
		t.Fatal(err)
	}
	world.bundles.bundles[address] = foreignBundle
	world.bundles.digests[repository+"@"+foreignBundle.Digest] = bundle.PulledBundle{
		Address: address,
		Digest:  foreignBundle.Digest,
		JSON:    data,
	}
}

func encodeJSON(t *testing.T, value any) []byte {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
