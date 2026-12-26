package engine

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/manifest"
	"github.com/sntns/nemo/next/pkg/records/memory"
)

// siteBundleJSON takes a parameter of every type. pin and password are secrets.
const siteBundleJSON = `{
	"definitions": {
		"text": {"type": "string"},
		"replicas": {"type": "integer", "minimum": 1, "maximum": 5, "default": 1},
		"size": {"type": "string", "enum": ["small", "large"]},
		"hosts": {"type": "object", "additionalProperties": {"type": "integer"}},
		"either": {"type": ["integer", "boolean"]},
		"pin": {"type": "integer", "writeOnly": true},
		"password": {"type": "string", "pattern": "^[a-z]+$", "writeOnly": true},
		"file": {"type": "string", "contentEncoding": "base64"}
	},
	"parameters": {
		"replicas": {"definition": "replicas", "destination": {"env": "REPLICAS"}},
		"size": {"definition": "size", "destination": {"env": "SIZE"}},
		"hosts": {"definition": "hosts", "destination": {"env": "HOSTS"}},
		"either": {"definition": "either", "destination": {"env": "EITHER"}},
		"pin": {"definition": "pin", "destination": {"env": "PIN"}},
		"password": {"definition": "password", "destination": {"env": "PASSWORD"}},
		"motd": {"definition": "file", "destination": {"env": "MOTD"}},
		"title": {"definition": "text", "destination": {"env": "TITLE"}}
	},
	"credentials": {
		"admin-token": {"env": "ADMIN_TOKEN"}
	}
}`

// manifestWithSite is the shop with the installation site. A test adds the inputs of site
// at its end.
const manifestWithSite = shopManifest + `
  - name: site
    bundle:
      version: 2.0.0
`

func newWorldWithSite(t *testing.T) *fakeWorld {
	t.Helper()
	world := newFakeWorld(t)
	world.bundles.pushBundle(t, "site", "2.0.0", decodeBundleDocument(t, siteBundleJSON))
	world.driver.RegisterProgram("registry.example.com/shop/site:2.0.0-installer", func(context.Context, driver.Operation, event.Sink) driver.Exit {
		return driver.Exit{}
	})
	return world
}

// getUpError returns the message of an up that must be refused before any installer runs.
func (w *fakeWorld) getUpError(t *testing.T, manifestYAML string, options UpOptions) string {
	t.Helper()
	_, err := w.engine.Up(t.Context(), Stack{Manifest: decodeManifest(t, manifestYAML)}, options)
	if !errors.Is(err, errdefs.ErrInvalid) {
		t.Fatalf("expected ErrInvalid, got %v", err)
	}
	if got := w.listActions(); len(got) > 0 {
		t.Fatalf("expected no installer run, got %v", got)
	}
	return err.Error()
}

// setDatabaseURL changes the output that the next runs of database give.
func (w *fakeWorld) setDatabaseURL(url string) {
	w.driver.RegisterProgram("registry.example.com/shop/database:16.2.0-installer", func(context.Context, driver.Operation, event.Sink) driver.Exit {
		return driver.Exit{Outputs: map[string][]byte{"url": []byte(url)}}
	})
}

func TestUpInvalidInputs(t *testing.T) {
	const siteBundle = "registry.example.com/shop/site:2.0.0"
	tests := []struct {
		name          string
		inputsYAML    string
		expectedError string
	}{
		{
			name:          "misspelled parameter",
			inputsYAML:    "    parameters: {replicsa: 2}\n",
			expectedError: "site: parameter replicsa is not declared by bundle " + siteBundle + "\n  Did you mean replicas?",
		},
		{
			name:          "undeclared parameter",
			inputsYAML:    "    parameters: {colour: blue}\n",
			expectedError: "site: parameter colour is not declared by bundle " + siteBundle,
		},
		{
			name:          "misspelled credential",
			inputsYAML:    "    credentials: [{name: admin-tokn, source: {value: hunter2}}]\n",
			expectedError: "site: credential admin-tokn is not declared by bundle " + siteBundle + "\n  Did you mean admin-token?",
		},
		{
			// The value of title would be recorded in clear.
			name:          "misspelled sensitive parameter",
			inputsYAML:    "    parameters: {title: hunter2}\n    sensitive: [titel]\n",
			expectedError: "site: sensitive parameter titel is not declared by bundle " + siteBundle + "\n  Did you mean title?",
		},
		{
			name:          "text for an integer",
			inputsYAML:    "    parameters: {replicas: abc}\n",
			expectedError: `site: parameter replicas: "abc" is not of type integer`,
		},
		{
			name:          "integer above the maximum",
			inputsYAML:    "    parameters: {replicas: 9}\n",
			expectedError: "site: parameter replicas: maximum: got 9, want 5",
		},
		{
			name:          "value out of an enum",
			inputsYAML:    "    parameters: {size: huge}\n",
			expectedError: "site: parameter size: value must be one of 'small', 'large'",
		},
		{
			name:          "invalid field of an object",
			inputsYAML:    "    parameters: {hosts: '{\"a\": \"b\"}'}\n",
			expectedError: "site: parameter hosts: at '/a': got string, want integer",
		},
		{
			name:          "neither of two types",
			inputsYAML:    "    parameters: {either: maybe}\n",
			expectedError: "site: parameter either: got string, want boolean or integer",
		},
		{
			name:          "secret of another type",
			inputsYAML:    "    parameters: {pin: hunter2}\n",
			expectedError: "site: parameter pin: value is not of type integer",
		},
		{
			name:          "secret that does not match its pattern",
			inputsYAML:    "    parameters: {password: HUNTER2}\n",
			expectedError: "site: parameter password: value does not match the definition of the parameter",
		},
		{
			name:          "source of another type",
			inputsYAML:    "    parameters: {replicas: {value: hunter2}}\n",
			expectedError: "site: parameter replicas: value is not of type integer",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			world := newWorldWithSite(t)
			upError := world.getUpError(t, manifestWithSite+tc.inputsYAML, UpOptions{})
			if upError != tc.expectedError {
				t.Errorf("expected the error\n%s\ngot\n%s", tc.expectedError, upError)
			}
			if strings.Contains(strings.ToLower(upError), "hunter2") {
				t.Errorf("expected no secret in the error, got %s", upError)
			}
		})
	}
}

// The installer gets each value as its bundle declares it.
func TestUpConvertsParameters(t *testing.T) {
	world := newWorldWithSite(t)
	manifestYAML := manifestWithSite + `
    parameters:
      replicas: " 3"
      size: large
      hosts: '{"b": 2, "a": 1}'
      either: "true"
      pin: 42
      motd: hello
      title: "3 "
`
	shop := Stack{Manifest: decodeManifest(t, manifestYAML)}

	_, err := world.engine.Up(t.Context(), shop, UpOptions{Installations: []string{"site"}})
	if err != nil {
		t.Fatal(err)
	}
	expectedEnvironment := map[string]string{
		"REPLICAS": "3",
		"SIZE":     "large",
		"HOSTS":    `{"a":1,"b":2}`,
		"EITHER":   "true",
		"PIN":      "42",
		"MOTD":     "aGVsbG8=",
		"TITLE":    "3 ",
	}
	environment := world.driver.Operations()[0].Environment
	for variableName, expectedValue := range expectedEnvironment {
		if got := environment[variableName]; got != expectedValue {
			t.Errorf("expected %s to be %q, got %q", variableName, expectedValue, got)
		}
	}
}

func TestUpReportsAllProblems(t *testing.T) {
	world := newWorldWithSite(t)
	manifestYAML := strings.Replace(manifestWithSite, "log-level: info", "log-levle: debug", 1) + `
    parameters:
      replicas: abc
      colour: blue
  - name: gone
    bundle:
      version: 9.9.9
`
	// It is not reported as undeclared: the bundle that cannot be read may declare it.
	callerInputs := manifest.CallerInputs{
		Parameters: map[string]manifest.Value{"replicsa": manifest.NewLiteralValue("2")},
	}

	upError := world.getUpError(t, manifestYAML, UpOptions{CallerInputs: callerInputs})
	const expectedError = `gone: docker://registry.example.com/shop/gone:9.9.9: not found
api: parameter log-levle is not declared by bundle registry.example.com/shop/api:1.4.0
  Did you mean log-level?
site: parameter colour is not declared by bundle registry.example.com/shop/site:2.0.0
site: parameter replicas: "abc" is not of type integer`
	if upError != expectedError {
		t.Errorf("expected the error\n%s\ngot\n%s", expectedError, upError)
	}
}

// manifestWithStore has a database, and a store that takes its port from it.
const manifestWithStore = manifestWithoutAPI + `
  - name: store
    bundle:
      version: 1.0.0
`

// newWorldWithStore returns a world where the parameter db-port of the bundle store, an
// integer, comes from the output url of its dependency db.
func newWorldWithStore(t *testing.T, dependencyJSON string) *fakeWorld {
	t.Helper()
	world := newFakeWorld(t)
	world.bundles.pushBundle(t, "store", "1.0.0", decodeBundleDocument(t, `{
		"definitions": {
			"port": {"type": "integer"}
		},
		"parameters": {
			"db-port": {
				"definition": "port",
				"destination": {"env": "DB_PORT"}
			}
		},
		"custom": {
			"io.cnab.dependencies": {
				"requires": {
					"db": `+dependencyJSON+`
				}
			},
			"io.cnab.parameter-sources": {
				"db-port": {
					"priority": ["dependencies.output"],
					"sources": {
						"dependencies.output": {"dependency": "db", "name": "url"}
					}
				}
			}
		}
	}`))
	world.driver.RegisterProgram("registry.example.com/shop/store:1.0.0-installer", func(context.Context, driver.Operation, event.Sink) driver.Exit {
		return driver.Exit{}
	})
	return world
}

// An output is checked once it is known: here it is not of the type of the parameter.
func TestUpInvalidDependencyOutput(t *testing.T) {
	world := newWorldWithStore(t, `{"bundle": "registry.example.com/shop/database"}`)
	shop := Stack{
		Manifest:       decodeManifest(t, manifestWithStore),
		RecordsBackend: memory.New(nil),
	}

	// The up stops before the store, and does not print the value.
	world.setDatabaseURL("s3cr3t")
	_, err := world.engine.Up(t.Context(), shop, UpOptions{})
	const expectedError = "parameter db-port from an output of database: value is not of type integer"
	if err == nil || !strings.Contains(err.Error(), expectedError) {
		t.Fatalf("expected the error %q, got %v", expectedError, err)
	}
	if strings.Contains(err.Error(), "s3cr3t") {
		t.Errorf("expected no value of an output in the error, got %v", err)
	}
	expectedActions := []string{"install database"}
	if got := world.listActions(); !slices.Equal(got, expectedActions) {
		t.Fatalf("expected %v, got %v", expectedActions, got)
	}

	// The store alone is refused with the recorded output.
	_, err = world.engine.Up(t.Context(), shop, UpOptions{Installations: []string{"store"}})
	const expectedErrorAlone = "store: parameter db-port takes an output of database, which is not valid: value is not of type integer"
	if err == nil || !strings.Contains(err.Error(), expectedErrorAlone) {
		t.Errorf("expected the error %q, got %v", expectedErrorAlone, err)
	}
	if got := world.listActions(); !slices.Equal(got, expectedActions) {
		t.Errorf("expected nothing more run, got %v", got)
	}

	// An up of both succeeds, once database gives a port.
	world.setDatabaseURL("5432\n")
	_, err = world.engine.Up(t.Context(), shop, UpOptions{})
	if err != nil {
		t.Fatalf("expected the up to succeed, got %v", err)
	}
	operations := world.driver.Operations()
	lastOperation := operations[len(operations)-1]
	if got := lastOperation.Environment["DB_PORT"]; got != "5432" {
		t.Errorf("expected the store to get the port 5432, got %q", got)
	}
}

// The output of an external installation is in the manifest: it is checked before
// anything runs.
func TestUpInvalidExternalOutput(t *testing.T) {
	world := newWorldWithStore(t, `{"bundle": "registry.example.com/shop/database"}`)
	shop := Stack{
		Manifest: decodeManifest(t, `
schemaVersion: 1
name: shop
target:
  orchestrator: swarm
remote: docker://registry.example.com/shop/{{.Component}}:{{.Version}}
installations:
  - name: database
    external:
      outputs:
        url:
          value: s3cr3t
  - name: store
    bundle:
      version: 1.0.0
`),
		RecordsBackend: memory.New(nil),
	}

	_, err := world.engine.Up(t.Context(), shop, UpOptions{})
	const expectedError = "which is not valid: value is not of type integer"
	if err == nil || !strings.Contains(err.Error(), expectedError) {
		t.Fatalf("expected the error %q, got %v", expectedError, err)
	}
	if strings.Contains(err.Error(), "s3cr3t") {
		t.Errorf("expected no value of an output in the error, got %v", err)
	}
	if got := world.listActions(); len(got) > 0 {
		t.Errorf("expected no installer run, got %v", got)
	}
}

func TestUpDependencyOfAnotherVersion(t *testing.T) {
	world := newWorldWithStore(t, `{
		"bundle": "registry.example.com/shop/database",
		"version": {"ranges": ["17.x"]}
	}`)
	upError := world.getUpError(t, manifestWithStore, UpOptions{})
	const expectedError = "store: dependency db (registry.example.com/shop/database) cannot be provided by database: version 16.2.0 is not in the allowed ranges 17.x"
	if upError != expectedError {
		t.Errorf("expected the error\n%s\ngot\n%s", expectedError, upError)
	}
}

// A repository of Docker Hub has a short name and a whole one: example/db is
// docker.io/example/db.
func TestUpDependencyOnDockerHub(t *testing.T) {
	world := newWorldWithStore(t, `{"bundle": "example/db"}`)
	world.setDatabaseURL("5432")
	databaseBundle := world.bundles.bundles["docker://registry.example.com/shop/database:16.2.0"]
	world.bundles.bundles["docker://docker.io/example/db:16.2.0"] = databaseBundle
	shop := Stack{
		Manifest: decodeManifest(t, `
schemaVersion: 1
name: shop
target:
  orchestrator: swarm
remote: docker://registry.example.com/shop/{{.Component}}:{{.Version}}
installations:
  - name: main
    bundle:
      repository: docker.io/example/db
      version: 16.2.0
  - name: store
    bundle:
      version: 1.0.0
`),
		RecordsBackend: memory.New(nil),
	}

	_, err := world.engine.Up(t.Context(), shop, UpOptions{})
	if err != nil {
		t.Fatal(err)
	}
	expectedActions := []string{"install main", "install store"}
	if got := world.listActions(); !slices.Equal(got, expectedActions) {
		t.Errorf("expected %v, got %v", expectedActions, got)
	}
}

// manifestWithUndeclaredInputs gives inputs to the whole stack: domian and admin-tokn are
// misspelled.
const manifestWithUndeclaredInputs = manifestWithSite + `
parameters:
  domian: example.com
  replicas: 2
credentials:
  - name: admin-tokn
    source:
      env: NOPE
`

// undeclaredCallerInputs are inputs of the command: replicsa and token are declared by no
// bundle.
var undeclaredCallerInputs = manifest.CallerInputs{
	Parameters: map[string]manifest.Value{
		"replicsa":  manifest.NewLiteralValue("2"),
		"log-level": manifest.NewLiteralValue("debug"),
	},
	Credentials: []manifest.Credential{
		{
			Name:   "token",
			Source: manifest.Source{Key: "value", Value: "hunter2"},
		},
	},
}

const undeclaredCallerInputsMessage = `shop: parameter replicsa, given to this command, is not declared by any bundle
  Did you mean replicas?
shop: credential token, given to this command, is not declared by any bundle`

// Several stacks may share the inputs of a file: those that no bundle declares are a
// warning. Those of the command are an error.
func TestUpUndeclaredInputsOfStack(t *testing.T) {
	world := newWorldWithSite(t)
	shop := Stack{
		Manifest:       decodeManifest(t, manifestWithUndeclaredInputs),
		RecordsBackend: memory.New(nil),
	}

	upPlan, err := world.engine.PlanUp(t.Context(), shop, UpOptions{})
	if err != nil {
		t.Fatal(err)
	}
	const expectedWarnings = `shop: parameter domian, given to the whole stack, is not declared by any bundle
shop: credential admin-tokn, given to the whole stack, is not declared by any bundle
  Did you mean admin-token?`
	if got := upPlan.Warnings.Error(); got != expectedWarnings {
		t.Errorf("expected the warnings\n%s\ngot\n%s", expectedWarnings, got)
	}

	_, err = world.engine.Up(t.Context(), shop, UpOptions{CallerInputs: undeclaredCallerInputs})
	if !errors.Is(err, errdefs.ErrInvalid) {
		t.Fatalf("expected ErrInvalid, got %v", err)
	}
	const expectedError = undeclaredCallerInputsMessage + `
warning: shop: parameter domian, given to the whole stack, is not declared by any bundle
warning: shop: credential admin-tokn, given to the whole stack, is not declared by any bundle
  Did you mean admin-token?`
	if err.Error() != expectedError {
		t.Errorf("expected the error\n%s\ngot\n%v", expectedError, err)
	}
	if got := world.listActions(); len(got) > 0 {
		t.Errorf("expected no installer run, got %v", got)
	}
}

// A command that names an installation checks its own inputs against that installation
// alone. It does not check the inputs of the whole stack: they may be for the others.
func TestPlanUpUndeclaredInputsOfOneInstallation(t *testing.T) {
	world := newWorldWithSite(t)
	shop := Stack{
		Manifest:       decodeManifest(t, manifestWithUndeclaredInputs),
		RecordsBackend: memory.New(nil),
	}
	siteAlone := UpOptions{Installations: []string{"site"}}
	siteAloneWithInputOfAPI := UpOptions{
		Installations: []string{"site"},
		CallerInputs: manifest.CallerInputs{
			Parameters: map[string]manifest.Value{"log-level": manifest.NewLiteralValue("debug")},
		},
	}

	upPlan, err := world.engine.PlanUp(t.Context(), shop, siteAlone)
	if err != nil {
		t.Fatal(err)
	}
	if len(upPlan.Warnings) > 0 {
		t.Errorf("expected no warning, got %v", upPlan.Warnings)
	}

	_, err = world.engine.PlanUp(t.Context(), shop, siteAloneWithInputOfAPI)
	const expectedError = "shop: parameter log-level, given to this command, is not declared by site"
	if err == nil || err.Error() != expectedError {
		t.Errorf("expected the error\n%s\ngot\n%v", expectedError, err)
	}

	// Once api is installed, the error names it.
	_, err = world.engine.Up(t.Context(), shop, UpOptions{})
	if err != nil {
		t.Fatal(err)
	}
	_, err = world.engine.PlanUp(t.Context(), shop, siteAloneWithInputOfAPI)
	const expectedErrorOnceInstalled = expectedError + "\n  Parameter log-level is declared by api, which this command does not name."
	if err == nil || err.Error() != expectedErrorOnceInstalled {
		t.Errorf("expected the error\n%s\ngot\n%v", expectedErrorOnceInstalled, err)
	}
}

// A down that stopped halfway runs again with the same inputs, some of which were for what
// is uninstalled by now: they are a warning.
func TestPlanDownUndeclaredInputs(t *testing.T) {
	world := newWorldWithSite(t)
	shop := Stack{
		Manifest:       decodeManifest(t, manifestWithUndeclaredInputs),
		RecordsBackend: memory.New(nil),
	}
	_, err := world.engine.Up(t.Context(), shop, UpOptions{})
	if err != nil {
		t.Fatal(err)
	}

	downPlan, err := world.engine.PlanDown(t.Context(), shop, DownOptions{CallerInputs: undeclaredCallerInputs})
	if err != nil {
		t.Fatal(err)
	}
	if got := downPlan.Warnings.Error(); got != undeclaredCallerInputsMessage {
		t.Errorf("expected the warnings\n%s\ngot\n%s", undeclaredCallerInputsMessage, got)
	}
}

// A person would believe that a key that is ignored is done.
func TestUpUnsupportedNetworks(t *testing.T) {
	world := newFakeWorld(t)
	manifestYAML := shopManifest + `
networks:
  edge:
    external: true
`
	shop := Stack{
		Manifest:       decodeManifest(t, manifestYAML),
		RecordsBackend: memory.New(nil),
	}

	_, err := world.engine.Up(t.Context(), shop, UpOptions{})
	if !errors.Is(err, errdefs.ErrNotImplemented) {
		t.Fatalf("expected ErrNotImplemented, got %v", err)
	}
	const expectedError = "networks: not supported yet: declare the networks in the bundles"
	if err.Error() != expectedError {
		t.Errorf("expected the error %q, got %q", expectedError, err)
	}
	if got := world.listActions(); len(got) > 0 {
		t.Errorf("expected no installer run, got %v", got)
	}
}
