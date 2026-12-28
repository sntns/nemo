package engine

// The parameters whose name starts with nemo- are given by nemo to the bundles that
// declare them.

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/manifest"
	"github.com/sntns/nemo/next/pkg/plan"
	"github.com/sntns/nemo/next/pkg/records/memory"
)

const siteWithNemoParametersJSON = `{
  "definitions": {
    "text": {"type": "string"},
    "types": {"type": "object"},
    "secret": {"type": "string", "writeOnly": true}
  },
  "parameters": {
    "nemo-orchestrator": {
      "definition": "text",
      "required": true,
      "destination": {"env": "NEMO_ORCHESTRATOR"}
    },
    "nemo-networks": {
      "definition": "text",
      "destination": {"env": "NEMO_NETWORKS"}
    },
    "nemo-volumes": {
      "definition": "text",
      "destination": {"env": "NEMO_VOLUMES"}
    },
    "nemo-registry-auth": {
      "definition": "secret",
      "required": true,
      "destination": {"env": "NEMO_REGISTRY_AUTH"}
    },
    "nemo-volume-types": {
      "definition": "types",
      "destination": {"env": "NEMO_VOLUME_TYPES"}
    }
  }
}`

const siteManifest = `
schemaVersion: 1
name: shop
target:
  orchestrator: swarm
remote: docker://registry.example.com/shop/{{.Component}}:{{.Version}}
installations:
  - name: database
    bundle:
      version: 16.2.0
  - name: site
    bundle:
      version: 2.0.0
`

// newSiteWorld has a site that takes the parameters of nemo. The database takes none.
func newSiteWorld(t *testing.T) *fakeWorld {
	t.Helper()
	world := newFakeWorld(t)
	world.bundles.pushBundle(t, "site", "2.0.0", decodeBundleDocument(t, siteWithNemoParametersJSON))
	world.driver.RegisterProgram("registry.example.com/shop/site:2.0.0-installer", succeedInstaller)
	return world
}

// addVolumeTypes adds the types of volume of the target to a manifest.
func addVolumeTypes(manifestText, volumeTypes string) string {
	return strings.Replace(manifestText, "orchestrator: swarm\n", "orchestrator: swarm\n"+volumeTypes, 1)
}

const nfsVolumeTypes = `  volumes:
    data:
      driver: local
      options: {type: nfs, o: '{{AppendJoin .Options ","}}', device: ':/{{.Stack}}/{{.Name}}'}
      provision:
        directory: '{{.Stack}}/{{.Name}}'
        volume: {driver: local, options: {type: nfs, device: ':/'}}
    nobody-uses: {driver: other}
`

// expectedVolumeTypes are nfsVolumeTypes as an installer gets them. It renders the
// templates itself, for each volume.
const expectedVolumeTypes = `{"data":{"driver":"local","options":{"device":":/{{.Stack}}/{{.Name}}","o":"{{AppendJoin .Options \",\"}}","type":"nfs"},` +
	`"provision":{"directory":"{{.Stack}}/{{.Name}}","volume":{"driver":"local","options":{"device":":/","type":"nfs"}}}},"nobody-uses":{"driver":"other"}}`

func TestUpVolumeTypes(t *testing.T) {
	// Given a target that has types of volume
	world := newSiteWorld(t)
	recordsStore := memory.New(nil)
	stack := Stack{
		Manifest: decodeManifest(t, addVolumeTypes(siteManifest, nfsVolumeTypes)),
		Records:  recordsStore,
	}
	if _, err := world.engine.Up(t.Context(), stack, UpOptions{}); err != nil {
		t.Fatal(err)
	}

	// Then only the bundle that declares them gets them
	volumeTypes := world.getLastEnvironment(t, "install site")["NEMO_VOLUME_TYPES"]
	if volumeTypes != expectedVolumeTypes {
		t.Errorf("expected volume types %s, got %s", expectedVolumeTypes, volumeTypes)
	}
	for variableName := range world.getLastEnvironment(t, "install database") {
		if strings.HasPrefix(variableName, "NEMO_VOLUME") {
			t.Errorf("expected database to get no volume type, got %s", variableName)
		}
	}

	// When the manifest does not list the site any more, nor the types that it used, then
	// its uninstall still gets them
	stackWithoutSite := Stack{
		Manifest: decodeManifest(t, manifestWithoutAPI),
		Records:  recordsStore,
	}
	if _, err := world.engine.Up(t.Context(), stackWithoutSite, UpOptions{}); err != nil {
		t.Fatal(err)
	}
	uninstallEnvironment := world.getLastEnvironment(t, "uninstall site")
	if uninstallEnvironment["NEMO_VOLUME_TYPES"] != expectedVolumeTypes {
		t.Errorf("expected volume types %s, got %s", expectedVolumeTypes, uninstallEnvironment["NEMO_VOLUME_TYPES"])
	}
	if uninstallEnvironment["NEMO_ORCHESTRATOR"] != "swarm" {
		t.Errorf("expected orchestrator swarm, got %q", uninstallEnvironment["NEMO_ORCHESTRATOR"])
	}
}

func TestPlanUpChangedVolumeTypes(t *testing.T) {
	tests := map[string]struct {
		volumeTypes     string
		expectedChanges []string
	}{
		"same types": {
			volumeTypes: nfsVolumeTypes,
		},
		"another device": {
			volumeTypes:     strings.Replace(nfsVolumeTypes, "device: ':/'", "device: ':/exports'", 1),
			expectedChanges: []string{"upgrade site: parameter nemo-volume-types changed"},
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			world := newSiteWorld(t)
			recordsStore := memory.New(nil)
			installedStack := Stack{
				Manifest: decodeManifest(t, addVolumeTypes(siteManifest, nfsVolumeTypes)),
				Records:  recordsStore,
			}
			if _, err := world.engine.Up(t.Context(), installedStack, UpOptions{}); err != nil {
				t.Fatal(err)
			}

			stack := Stack{
				Manifest: decodeManifest(t, addVolumeTypes(siteManifest, test.volumeTypes)),
				Records:  recordsStore,
			}
			upPlan, err := world.engine.PlanUp(t.Context(), stack, UpOptions{Policy: plan.PolicyOnChange})
			if err != nil {
				t.Fatal(err)
			}

			var changes []string
			for _, node := range upPlan.Nodes {
				for _, cause := range node.Causes {
					changes = append(changes, string(node.Action)+" "+node.Name+": "+cause.String())
				}
			}
			if !slices.Equal(changes, test.expectedChanges) {
				t.Errorf("expected changes %q, got %q", test.expectedChanges, changes)
			}
		})
	}
}

func TestInvalidVolumeTypes(t *testing.T) {
	tests := map[string]struct {
		volumeTypes   string
		expectedError string
	}{
		"unknown key of a type": {
			volumeTypes:   "  volumes: {data: {driver: local, option: {type: nfs}}}\n",
			expectedError: "target.volumes.data.option: unknown key. Did you mean options?",
		},
		"unknown key of a provision": {
			volumeTypes:   "  volumes: {data: {provision: {directory: a, volum: {driver: local}}}}\n",
			expectedError: "target.volumes.data.provision.volum: unknown key. Did you mean volume?",
		},
		"provision without directory": {
			volumeTypes:   "  volumes: {data: {driver: local, provision: {volume: {driver: local}}}}\n",
			expectedError: "target.volumes.data: provision: (directory: cannot be blank.)",
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			manifestText := addVolumeTypes(siteManifest, test.volumeTypes)

			// The unknown keys are found by Decode, the rest by Validate.
			decodedManifest, err := manifest.Decode([]byte(manifestText), t.TempDir())
			if err == nil {
				err = decodedManifest.Validate()
			}

			if !errors.Is(err, errdefs.ErrInvalid) {
				t.Errorf("expected error %v, got %v", errdefs.ErrInvalid, err)
			}
			checkErrorContains(t, err, test.expectedError)
		})
	}
}

func TestUpGivenNemoParameter(t *testing.T) {
	world := newSiteWorld(t)

	upError := world.getUpError(t, siteManifest+"    parameters: {nemo-orchestrator: compose}\n", UpOptions{})

	expectedError := "site: parameter nemo-orchestrator is reserved for nemo and cannot be given"
	if upError != expectedError {
		t.Errorf("expected error %q, got %q", expectedError, upError)
	}
}

// A parameter of the whole stack may have the name of one of nemo: other bundles may
// take it. The value of nemo wins.
func TestNemoParametersOfTheStack(t *testing.T) {
	const expectedNetworks = `{"edge":{"name":"edge-of-the-host","external":true}}`
	const expectedVolumes = `{"media":{"name":"media-of-the-host","external":true},"uploads":{"driver":"local","options":{"type":"nfs"}}}`

	// Given a stack that has networks and volumes, and a parameter of the name of one of nemo
	world := newSiteWorld(t)
	recordsStore := memory.New(nil)
	stackWithVolumes := Stack{
		Manifest: decodeManifest(t, siteManifest+`parameters: {nemo-orchestrator: compose}
volumes:
  uploads: {driver: local, driver_opts: {type: nfs}}
  media: {external: true, name: media-of-the-host}
networks:
  edge: {external: true, name: edge-of-the-host}
  back: {internal: true}
`),
		Records: recordsStore,
	}
	if _, err := world.engine.Up(t.Context(), stackWithVolumes, UpOptions{}); err != nil {
		t.Fatal(err)
	}
	installEnvironment := world.getLastEnvironment(t, "install site")
	if installEnvironment["NEMO_ORCHESTRATOR"] != "swarm" {
		t.Errorf("expected orchestrator swarm, got %q", installEnvironment["NEMO_ORCHESTRATOR"])
	}
	// The network back has nothing that gill needs.
	if installEnvironment["NEMO_NETWORKS"] != expectedNetworks {
		t.Errorf("expected networks %s, got %s", expectedNetworks, installEnvironment["NEMO_NETWORKS"])
	}
	if installEnvironment["NEMO_VOLUMES"] != expectedVolumes {
		t.Errorf("expected volumes %s, got %s", expectedVolumes, installEnvironment["NEMO_VOLUMES"])
	}
	if installEnvironment["NEMO_VOLUME_TYPES"] != "{}" {
		t.Errorf("expected no volume type, got %s", installEnvironment["NEMO_VOLUME_TYPES"])
	}

	// When the volumes are removed from the manifest, then an up changes the site, and a
	// down does not need them
	stackWithoutVolumes := Stack{
		Manifest: decodeManifest(t, siteManifest),
		Records:  recordsStore,
	}
	upPlan, err := world.engine.PlanUp(t.Context(), stackWithoutVolumes, UpOptions{Policy: plan.PolicyOnChange})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(upPlan.String(), "parameter nemo-volumes changed") {
		t.Errorf("expected the volumes changed, got %v", upPlan)
	}
	if _, err := world.engine.PlanDown(t.Context(), stackWithoutVolumes, DownOptions{}); err != nil {
		t.Errorf("expected a plan, got %v", err)
	}

	// And the uninstall gets the values of the install, whatever the command gives
	downOptions := DownOptions{
		CallerInputs: manifest.CallerInputs{
			Parameters: map[string]manifest.Value{"nemo-orchestrator": manifest.NewLiteralValue("compose")},
		},
	}
	if _, err := world.engine.Down(t.Context(), stackWithoutVolumes, downOptions); err != nil {
		t.Fatal(err)
	}
	uninstallEnvironment := world.getLastEnvironment(t, "uninstall site")
	if uninstallEnvironment["NEMO_ORCHESTRATOR"] != "swarm" {
		t.Errorf("expected orchestrator swarm, got %q", uninstallEnvironment["NEMO_ORCHESTRATOR"])
	}
	if uninstallEnvironment["NEMO_VOLUMES"] != expectedVolumes {
		t.Errorf("expected volumes %s, got %s", expectedVolumes, uninstallEnvironment["NEMO_VOLUMES"])
	}
}
