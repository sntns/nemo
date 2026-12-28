package engine

import (
	"slices"
	"strings"
	"testing"

	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/plan/plantest"
	"github.com/sntns/nemo/next/pkg/records/memory"
)

func TestDown(t *testing.T) {
	// Given a stack that dropped its api
	world := newFakeWorld(t)
	stack := Stack{Manifest: decodeManifest(t, shopManifest)}
	if _, err := world.engine.Up(t.Context(), stack, UpOptions{}); err != nil {
		t.Fatal(err)
	}
	stackWithoutAPI := Stack{Manifest: decodeManifest(t, manifestWithoutAPI)}
	if _, err := world.engine.Up(t.Context(), stackWithoutAPI, UpOptions{}); err != nil {
		t.Fatal(err)
	}

	// When it is uninstalled
	result, err := world.engine.Down(t.Context(), stackWithoutAPI, DownOptions{})
	if err != nil {
		t.Fatal(err)
	}

	// Then the network goes after the last installation
	expectedNodes := []string{
		"installation:database uninstall requested",
		"network:shop_default remove unused after: installation:database",
	}
	if nodes := plantest.FormatNodes(result.Plan); !slices.Equal(nodes, expectedNodes) {
		t.Errorf("expected plan %q, got %q", expectedNodes, nodes)
	}
	if world.target.HasNetwork("shop_default") {
		t.Error("expected the network removed")
	}
}

// Records would say that the stack was here.
func TestDownWithoutRecordsWritesNone(t *testing.T) {
	world := newFakeWorld(t)
	recordsStore := memory.New(nil)
	stack := Stack{
		Manifest: decodeManifest(t, shopManifest),
		Records:  recordsStore,
	}

	result, err := world.engine.Down(t.Context(), stack, DownOptions{})
	if err != nil {
		t.Fatal(err)
	}

	if len(result.Plan.Warnings) != 1 {
		t.Fatalf("expected one warning, got %v", result.Plan.Warnings)
	}
	expectedWarning := "the stack has no records: nothing to uninstall"
	if result.Plan.Warnings[0].Summary != expectedWarning {
		t.Errorf("expected warning %q, got %q", expectedWarning, result.Plan.Warnings[0].Summary)
	}
	if recordsStore.Document() != nil {
		t.Errorf("expected no records written, got %s", recordsStore.Document())
	}
}

// The volume was put by a run that no nemo recorded: it is found by the label of the
// stack.
func TestDownVolumesAfterKill(t *testing.T) {
	// Given a stack whose killed upgrade left a volume
	world := newFakeWorld(t)
	recordsStore := memory.New(nil)
	stack := Stack{
		Manifest: decodeManifest(t, shopManifest),
		Records:  recordsStore,
	}
	if _, err := world.engine.Up(t.Context(), stack, UpOptions{}); err != nil {
		t.Fatal(err)
	}
	recordKilledRun(t, world, recordsStore, "database", "16.2.0", "01KILLED", "upgrade")
	addRunObject(world, "database", "01KILLED", "upgrade", driver.StateExited, driver.Exit{})
	world.addInstallationVolume("database", "shop_database_data")

	// When the stack is uninstalled with its volumes, then the volume is removed
	downOptions := DownOptions{RemoveVolumes: true}
	if _, err := world.engine.Down(t.Context(), stack, downOptions); err != nil {
		t.Fatal(err)
	}
	if world.target.HasVolume("shop_database_data") {
		t.Errorf("expected the volume removed, got the calls %v", world.target.Calls())
	}

	// And the next down has nothing to do
	nextPlan, err := world.engine.PlanDown(t.Context(), stack, downOptions)
	if err != nil {
		t.Fatal(err)
	}
	if len(nextPlan.Nodes) != 0 {
		t.Errorf("expected an empty plan, got %v", nextPlan)
	}
}

const bundleWithoutDependencyJSON = `{
  "definitions": {
    "text": {"type": "string"}
  }
}`

const bundleThatRequiresWebJSON = `{
  "definitions": {
    "text": {"type": "string"}
  },
  "custom": {
    "io.cnab.dependencies": {
      "requires": {
        "web": {"bundle": "registry.example.com/shop/web"}
      }
    }
  }
}`

const bundleThatRequiresCacheJSON = `{
  "definitions": {
    "text": {"type": "string"}
  },
  "custom": {
    "io.cnab.dependencies": {
      "requires": {
        "cache": {"bundle": "registry.example.com/shop/cache"}
      }
    }
  }
}`

// The dependency of the former version was recorded beside that of the new one: the two
// made a cycle, and no down could end.
func TestDownReversedDependency(t *testing.T) {
	// Given a cache that required web, then a web that requires cache
	world := newFakeWorld(t)
	world.bundles.pushBundle(t, "cache", "1.0.0", decodeBundleDocument(t, bundleThatRequiresWebJSON))
	world.bundles.pushBundle(t, "web", "1.0.0", decodeBundleDocument(t, bundleWithoutDependencyJSON))
	world.bundles.pushBundle(t, "cache", "2.0.0", decodeBundleDocument(t, bundleWithoutDependencyJSON))
	world.bundles.pushBundle(t, "web", "2.0.0", decodeBundleDocument(t, bundleThatRequiresCacheJSON))
	for _, image := range []string{
		"registry.example.com/shop/cache:1.0.0-installer",
		"registry.example.com/shop/web:1.0.0-installer",
		"registry.example.com/shop/cache:2.0.0-installer",
		"registry.example.com/shop/web:2.0.0-installer",
	} {
		world.driver.RegisterProgram(image, succeedInstaller)
	}
	newStackAtVersion := func(version string) Stack {
		return Stack{Manifest: decodeManifest(t, `
schemaVersion: 1
name: shop
target: {orchestrator: swarm}
remote: docker://registry.example.com/shop/{{.Component}}:{{.Version}}
installations:
  - {name: cache, bundle: {version: `+version+`}}
  - {name: web, bundle: {version: `+version+`}}
`)}
	}
	if _, err := world.engine.Up(t.Context(), newStackAtVersion("1.0.0"), UpOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := world.engine.Up(t.Context(), newStackAtVersion("2.0.0"), UpOptions{}); err != nil {
		t.Fatal(err)
	}

	// When the stack is uninstalled, then it succeeds
	if _, err := world.engine.Down(t.Context(), newStackAtVersion("2.0.0"), DownOptions{}); err != nil {
		t.Errorf("expected the stack uninstalled, got %v", err)
	}
}

const bundleWithPasswordOfInstallJSON = `{
  "definitions": {
    "secret": {"type": "string", "writeOnly": true}
  },
  "parameters": {
    "admin-password": {
      "definition": "secret",
      "destination": {"env": "ADMIN_PASSWORD"},
      "required": true,
      "applyTo": ["install", "upgrade"]
    }
  }
}`

const bundleWithPasswordOfEveryActionJSON = `{
  "definitions": {
    "secret": {"type": "string", "writeOnly": true}
  },
  "parameters": {
    "admin-password": {
      "definition": "secret",
      "destination": {"env": "ADMIN_PASSWORD"},
      "required": true
    }
  }
}`

// The records do not have the value of a sensitive parameter. If the uninstall takes it,
// the caller must give it again.
func TestDownSensitiveParameter(t *testing.T) {
	// Given two installations with a password, that only vendor needs for its uninstall
	world := newFakeWorld(t)
	world.bundles.pushBundle(t, "built", "1.0.0", decodeBundleDocument(t, bundleWithPasswordOfInstallJSON))
	world.driver.RegisterProgram("registry.example.com/shop/built:1.0.0-installer", succeedInstaller)
	pushForeignBundle(t, world, "vendor", "1.0.0", decodeBundleDocument(t, bundleWithPasswordOfEveryActionJSON))
	world.driver.RegisterProgram("registry.example.com/shop/vendor:1.0.0-installer", succeedInstaller)
	const manifestHead = `
schemaVersion: 1
name: shop
target: {orchestrator: swarm}
remote: docker://registry.example.com/shop/{{.Component}}:{{.Version}}
`
	const installationsWithoutPassword = `installations:
  - {name: built, bundle: {version: 1.0.0}}
  - {name: vendor, bundle: {version: 1.0.0}}
`
	const installationsWithPassword = `installations:
  - {name: built, bundle: {version: 1.0.0}, parameters: {admin-password: hunter2}}
  - {name: vendor, bundle: {version: 1.0.0}, parameters: {admin-password: hunter2}}
`
	installedStack := Stack{Manifest: decodeManifest(t, manifestHead+installationsWithPassword)}
	if _, err := world.engine.Up(t.Context(), installedStack, UpOptions{}); err != nil {
		t.Fatal(err)
	}

	// When the password is missing, then vendor is refused
	for name, stackInputs := range map[string]string{
		"given nowhere":       "",
		"given as credential": "credentials: [{name: admin-password, source: {value: hunter2}}]\n",
	} {
		t.Run(name, func(t *testing.T) {
			stack := Stack{Manifest: decodeManifest(t, manifestHead+stackInputs+installationsWithoutPassword)}
			_, err := world.engine.PlanDown(t.Context(), stack, DownOptions{})
			checkErrorContains(t, err, "parameter admin-password is required to uninstall")
			if strings.Contains(err.Error(), "built") {
				t.Errorf("expected no error about built, got %v", err)
			}
		})
	}

	// When it is given to the stack, then only the uninstall of vendor gets it
	stackWithPassword := Stack{
		Manifest: decodeManifest(t, manifestHead+"parameters: {admin-password: hunter2}\n"+installationsWithoutPassword),
	}
	if _, err := world.engine.Down(t.Context(), stackWithPassword, DownOptions{}); err != nil {
		t.Fatal(err)
	}
	if password := world.getLastEnvironment(t, "uninstall vendor")["ADMIN_PASSWORD"]; password != "hunter2" {
		t.Errorf("expected vendor to get its password, got %q", password)
	}
	if password := world.getLastEnvironment(t, "uninstall built")["ADMIN_PASSWORD"]; password != "" {
		t.Errorf("expected built to get no password, got %q", password)
	}
}

// The error names the installation once.
func TestPlanDownUnreadableParameter(t *testing.T) {
	world := newFakeWorld(t)
	pushForeignBundle(t, world, "vendor", "1.0.0", decodeBundleDocument(t, vendorBundleWithOptionalPurgeJSON))
	world.driver.RegisterProgram("registry.example.com/shop/vendor:1.0.0-installer", succeedInstaller)
	recordsStore := memory.New(nil)
	stack := Stack{
		Manifest: decodeManifest(t, manifestWithoutAPI+"  - {name: vendor, bundle: {version: 1.0.0}, parameters: {purge: none}}\n"),
		Records:  recordsStore,
	}
	if _, err := world.engine.Up(t.Context(), stack, UpOptions{}); err != nil {
		t.Fatal(err)
	}

	unreadableStack := Stack{
		Manifest: decodeManifest(t, manifestWithoutAPI+"  - {name: vendor, bundle: {version: 1.0.0}, parameters: {purge: {path: /nowhere/purge}}}\n"),
		Records:  recordsStore,
	}
	_, err := world.engine.PlanDown(t.Context(), unreadableStack, DownOptions{Installations: []string{"vendor"}})

	checkErrorContains(t, err, "vendor: parameter purge: ")
	if strings.Contains(err.Error(), "vendor: vendor") {
		t.Errorf("expected the installation named once, got %v", err)
	}
}
