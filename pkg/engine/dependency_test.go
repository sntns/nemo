package engine

import (
	"context"
	"errors"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/sntns/nemo/pkg/driver"
	"github.com/sntns/nemo/pkg/errdefs"
	"github.com/sntns/nemo/pkg/event"
	"github.com/sntns/nemo/pkg/manifest"
	"github.com/sntns/nemo/pkg/records"
	"github.com/sntns/nemo/pkg/records/memory"
)

// The status and the uninstall of store take the output of database too, even if the
// manifest does not list them any more.
func TestDependencyOutputOfEveryAction(t *testing.T) {
	manifestWithoutInstallations := decodeManifest(t, `
schemaVersion: 1
name: shop
target:
  orchestrator: swarm
remote: docker://registry.example.com/shop/{{.Component}}:{{.Version}}
installations: []
`)
	tests := []struct {
		name      string
		uninstall func(ctx context.Context, engine *Engine, shop Stack) error
	}{
		{
			name: "down",
			uninstall: func(ctx context.Context, engine *Engine, shop Stack) error {
				_, err := engine.Down(ctx, shop, DownOptions{})
				return err
			},
		},
		{
			name: "up without installations",
			uninstall: func(ctx context.Context, engine *Engine, shop Stack) error {
				shop.Manifest = manifestWithoutInstallations
				_, err := engine.Up(ctx, shop, UpOptions{})
				return err
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// Given a store that needs the URL of its database
			world := newFakeWorld(t)
			pushForeignBundle(t, world, "store", "1.0.0", decodeBundleDocument(t, `{
				"definitions": {
					"text": {"type": "string"},
					"secret": {"type": "string", "writeOnly": true}
				},
				"parameters": {
					"db-url": {
						"definition": "secret",
						"required": true,
						"destination": {"env": "DB_URL"}
					}
				},
				"actions": {
					"io.cnab.status": {"modifies": false}
				},
				"outputs": {
					"status": {
						"definition": "text",
						"path": "/cnab/app/outputs/status",
						"applyTo": ["io.cnab.status"]
					}
				},
				"custom": {
					"io.cnab.dependencies": {
						"requires": {
							"db": {"bundle": "registry.example.com/shop/database"}
						}
					},
					"io.cnab.parameter-sources": {
						"db-url": {
							"priority": ["dependencies.output"],
							"sources": {
								"dependencies.output": {"dependency": "db", "name": "url"}
							}
						}
					}
				}
			}`))
			receivedURLs := map[string]string{}
			world.driver.RegisterProgram("registry.example.com/shop/store:1.0.0-installer", func(_ context.Context, operation driver.Operation, _ event.Sink) driver.Exit {
				receivedURLs[operation.Action] = operation.Environment["DB_URL"]
				return driver.Exit{Outputs: map[string][]byte{"status": []byte(`{"status":"Ready"}`)}}
			})
			shop := Stack{
				Manifest: decodeManifest(t, manifestWithStore),
				Records:  memory.New(nil),
			}

			// When it is installed, asked for its status and uninstalled
			_, err := world.engine.Up(t.Context(), shop, UpOptions{})
			if err != nil {
				t.Fatal(err)
			}
			if got := world.getStatusAnswer(t, shop, "store", manifest.CallerInputs{}); got != "Ready" {
				t.Fatalf("expected the status Ready, got %s", got)
			}
			err = tc.uninstall(t.Context(), world.engine, shop)
			if err != nil {
				t.Fatal(err)
			}

			// Then each action got the URL
			expectedURLs := map[string]string{
				"install":        "postgres://shop_database:5432",
				"io.cnab.status": "postgres://shop_database:5432",
				"uninstall":      "postgres://shop_database:5432",
			}
			if !maps.Equal(receivedURLs, expectedURLs) {
				t.Errorf("expected the URLs %v, got %v", expectedURLs, receivedURLs)
			}
		})
	}
}

// checkAPIAloneRefused checks that api is not installed without its database, and that the
// error names database.
func checkAPIAloneRefused(t *testing.T, world *fakeWorld, shop Stack) {
	t.Helper()
	apiAlone := UpOptions{Installations: []string{"api"}}
	actionCount := len(world.listActions())
	_, planError := world.engine.PlanUp(t.Context(), shop, apiAlone)
	_, upError := world.engine.Up(t.Context(), shop, apiAlone)

	if !errors.Is(planError, errdefs.ErrPrecondition) {
		t.Fatalf("PlanUp: expected ErrPrecondition, got %v", planError)
	}
	if !strings.Contains(planError.Error(), "database") {
		t.Errorf("PlanUp: expected an error that names database, got %v", planError)
	}
	if !errors.Is(upError, errdefs.ErrPrecondition) {
		t.Fatalf("Up: expected ErrPrecondition, got %v", upError)
	}
	if !strings.Contains(upError.Error(), "database") {
		t.Errorf("Up: expected an error that names database, got %v", upError)
	}
	if got := world.listActions()[actionCount:]; len(got) > 0 {
		t.Errorf("expected no installer run, got %v", got)
	}
}

func TestUpOneInstallationWithoutItsDependency(t *testing.T) {
	world := newFakeWorld(t)
	shop := Stack{
		Manifest: decodeManifest(t, shopManifest),
		Records:  memory.New(nil),
	}

	// Nothing is installed.
	checkAPIAloneRefused(t, world, shop)

	// The dependency is installed.
	_, err := world.engine.Up(t.Context(), shop, UpOptions{})
	if err != nil {
		t.Fatal(err)
	}
	_, err = world.engine.Up(t.Context(), shop, UpOptions{Installations: []string{"api"}})
	if err != nil {
		t.Fatalf("expected the up of api to succeed, got %v", err)
	}

	// The dependency is uninstalled.
	_, err = world.engine.Down(t.Context(), shop, DownOptions{})
	if err != nil {
		t.Fatal(err)
	}
	checkAPIAloneRefused(t, world, shop)
}

// A status and an uninstall run with the parameters of the install, whatever the manifest
// says since. The manifest gives the parameters that the install does not take, and the
// command wins over both.
func TestParametersOfStatusAndUninstall(t *testing.T) {
	// Given a store whose parameters are not all for the same actions
	world := newFakeWorld(t)
	pushForeignBundle(t, world, "store", "1.0.0", decodeBundleDocument(t, `{
		"definitions": {
			"text": {"type": "string"}
		},
		"parameters": {
			"size": {
				"definition": "text",
				"destination": {"env": "SIZE"}
			},
			"zone": {
				"definition": "text",
				"destination": {"env": "ZONE"}
			},
			"depth": {
				"definition": "text",
				"destination": {"env": "DEPTH"},
				"applyTo": ["io.cnab.status"]
			},
			"purge": {
				"definition": "text",
				"destination": {"env": "PURGE"},
				"applyTo": ["uninstall"]
			},
			"grace": {
				"definition": "text",
				"destination": {"env": "GRACE"},
				"applyTo": ["uninstall", "io.cnab.status"]
			}
		},
		"actions": {
			"io.cnab.status": {"modifies": false}
		},
		"outputs": {
			"status": {
				"definition": "text",
				"path": "/cnab/app/outputs/status",
				"applyTo": ["io.cnab.status"]
			}
		},
		"custom": {}
	}`))
	receivedParameters := map[string]string{}
	world.driver.RegisterProgram("registry.example.com/shop/store:1.0.0-installer", func(_ context.Context, operation driver.Operation, _ event.Sink) driver.Exit {
		var parameters []string
		for _, variableName := range []string{"SIZE", "ZONE", "DEPTH", "PURGE", "GRACE"} {
			value := operation.Environment[variableName]
			if value != "" {
				parameters = append(parameters, variableName+"="+value)
			}
		}
		receivedParameters[operation.Action] = strings.Join(parameters, " ")
		return driver.Exit{Outputs: map[string][]byte{"status": []byte(`{"status":"Ready"}`)}}
	})
	shop := Stack{
		Manifest: decodeManifest(t, manifestWithStore+`
    parameters:
      size: "\e[1msmall"
      depth: deep
      purge: all
parameters:
  grace: 10s
`),
		Records: memory.New(nil),
	}

	// When it is installed
	_, err := world.engine.Up(t.Context(), shop, UpOptions{})
	if err != nil {
		t.Fatal(err)
	}
	expectedParameters := "SIZE=\x1b[1msmall"
	if got := receivedParameters["install"]; got != expectedParameters {
		t.Errorf("install: expected %q, got %q", expectedParameters, got)
	}

	// And its manifest changes: size is another, and zone is new
	shop.Manifest = decodeManifest(t, manifestWithStore+`
    parameters:
      size: large
      depth: deep
      purge: all
parameters:
  grace: 10s
  zone: north
`)

	// Then a status has the size of the install
	world.getStatusAnswer(t, shop, "store", manifest.CallerInputs{})
	expectedParameters = "SIZE=\x1b[1msmall DEPTH=deep GRACE=10s"
	if got := receivedParameters["io.cnab.status"]; got != expectedParameters {
		t.Errorf("status: expected %q, got %q", expectedParameters, got)
	}

	// And a status with a size has it
	world.getStatusAnswer(t, shop, "store", manifest.CallerInputs{
		Parameters: map[string]manifest.Value{"size": manifest.NewLiteralValue("huge")},
	})
	expectedParameters = "SIZE=huge DEPTH=deep GRACE=10s"
	if got := receivedParameters["io.cnab.status"]; got != expectedParameters {
		t.Errorf("status with a size: expected %q, got %q", expectedParameters, got)
	}

	// And an uninstall has the size of the install
	_, err = world.engine.Down(t.Context(), shop, DownOptions{Installations: []string{"store"}})
	if err != nil {
		t.Fatal(err)
	}
	expectedParameters = "SIZE=\x1b[1msmall PURGE=all GRACE=10s"
	if got := receivedParameters["uninstall"]; got != expectedParameters {
		t.Errorf("uninstall: expected %q, got %q", expectedParameters, got)
	}
}

// The error is about store alone: the dependency of api is there.
func TestPlanUpMissingDependency(t *testing.T) {
	world := newFakeWorld(t)
	pushForeignBundle(t, world, "store", "1.0.0", decodeBundleDocument(t, `{
		"custom": {
			"io.cnab.dependencies": {
				"requires": {
					"cache": {"bundle": "registry.example.com/shop/cache"}
				}
			}
		}
	}`))
	shop := Stack{
		Manifest: decodeManifest(t, shopManifest+`
  - name: store
    bundle:
      version: 1.0.0
`),
		Records: memory.New(nil),
	}

	_, err := world.engine.PlanUp(t.Context(), shop, UpOptions{})
	problems := errdefs.AsDiagnostics(err)
	if len(problems) != 1 {
		t.Fatalf("expected one problem, got %v", err)
	}
	if problems[0].Subject != "store" {
		t.Errorf("expected a problem of store, got %s", problems[0].Subject)
	}
	if !strings.Contains(err.Error(), "dependency cache (") {
		t.Errorf("expected the message %q, got %v", "dependency cache (", err)
	}
}

// The error says which value is missing, whose output it was, and how to give it.
func TestDownOutputMissingFromRecords(t *testing.T) {
	// Given a store, and the records without the output that it needs
	world := newFakeWorld(t)
	pushForeignBundle(t, world, "store", "1.0.0", decodeBundleDocument(t, `{
		"definitions": {
			"text": {"type": "string"}
		},
		"parameters": {
			"db-url": {
				"definition": "text",
				"destination": {"env": "DB_URL"}
			}
		},
		"custom": {
			"io.cnab.dependencies": {
				"requires": {
					"db": {"bundle": "registry.example.com/shop/database"}
				}
			},
			"io.cnab.parameter-sources": {
				"db-url": {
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
	shop := Stack{
		Manifest: decodeManifest(t, manifestWithStore),
		Records:  memory.New(nil),
	}
	_, err := world.engine.Up(t.Context(), shop, UpOptions{})
	if err != nil {
		t.Fatal(err)
	}
	changeStackRecords(t, world, shop, func(stackRecords *records.StackRecords) {
		delete(stackRecords.Installations["database"].Outputs, "url")
	})

	// When it is uninstalled, then the value is asked
	_, err = world.engine.Down(t.Context(), shop, DownOptions{Installations: []string{"store"}})
	if !errors.Is(err, errdefs.ErrPrecondition) {
		t.Fatalf("expected ErrPrecondition, got %v", err)
	}
	const expectedError = "store: parameter db-url takes an output of database, but this output is not in the records"
	if !strings.Contains(err.Error(), expectedError) {
		t.Fatalf("expected the error %q, got %v", expectedError, err)
	}
	remedy := errdefs.AsDiagnostics(err)[0].Remedy
	expectedRemedy := errdefs.Remedy{
		Code:         errdefs.RemedyGiveParameterAgain,
		Installation: "store",
		Inputs:       []string{"db-url"},
	}
	if !reflect.DeepEqual(remedy, expectedRemedy) {
		t.Errorf("expected the remedy %+v, got %+v", expectedRemedy, remedy)
	}

	// When the caller gives it, then it is uninstalled
	_, err = world.engine.Down(t.Context(), shop, DownOptions{
		Installations: []string{"store"},
		CallerInputs: manifest.CallerInputs{
			Parameters: map[string]manifest.Value{"db-url": manifest.NewLiteralValue("postgres://old")},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	expectedActions := []string{"install database", "install store", "uninstall store"}
	if got := world.listActions(); !slices.Equal(got, expectedActions) {
		t.Fatalf("expected %v, got %v", expectedActions, got)
	}
	uninstallOperation := world.driver.Operations()[2]
	if got := uninstallOperation.Environment["DB_URL"]; got != "postgres://old" {
		t.Errorf("expected the uninstall to get the URL postgres://old, got %q", got)
	}
}

// An uninstall that cannot run is refused with the plan: web would be uninstalled, and the
// stack would be half there.
func TestDownExternalOutputNoLongerGiven(t *testing.T) {
	const externalManifest = `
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
          value: "5432"
  - name: store
    bundle:
      version: 1.0.0
  - name: web
    bundle:
      version: 1.0.0
`
	// Given a store that was installed with an output of an external database
	world := newWorldWithStore(t, `{"bundle": "registry.example.com/shop/database"}`)
	pushForeignBundle(t, world, "web", "1.0.0", decodeBundleDocument(t, `{}`))
	world.driver.RegisterProgram("registry.example.com/shop/web:1.0.0-installer", succeedInstaller)
	shop := Stack{Manifest: decodeManifest(t, externalManifest), Records: memory.New(nil)}
	if _, err := world.engine.Up(t.Context(), shop, UpOptions{}); err != nil {
		t.Fatal(err)
	}
	actionCount := len(world.listActions())

	// When the manifest does not give this output any more
	delete(shop.Manifest.Installations[0].External.Outputs, "url")
	_, planError := world.engine.PlanDown(t.Context(), shop, DownOptions{})
	_, downError := world.engine.Down(t.Context(), shop, DownOptions{})

	// Then the down is refused, and nothing is uninstalled
	const expectedError = "store: parameter db-port takes an output of database, which is external and does not give this output"
	for _, err := range []error{planError, downError} {
		if err == nil {
			t.Errorf("expected the error %q, got no error", expectedError)
			continue
		}
		checkErrorContains(t, err, expectedError)
	}
	checkActions(t, world.listActions()[actionCount:])
}

// Without a value that it requires, the bundle would give the status of something else.
func TestStatusOutputMissingFromRecords(t *testing.T) {
	tests := []struct {
		name           string
		isRequired     string
		expectedStatus string
	}{
		{
			name:           "required parameter",
			isRequired:     "true",
			expectedStatus: "store: io.cnab.status: parameter db-url takes an output of database, but this output is not in the records",
		},
		{
			name:           "optional parameter",
			isRequired:     "false",
			expectedStatus: "Ready",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			world := newFakeWorld(t)
			pushForeignBundle(t, world, "store", "1.0.0", decodeBundleDocument(t, `{
				"definitions": {
					"text": {"type": "string"}
				},
				"parameters": {
					"db-url": {
						"definition": "text",
						"required": `+tc.isRequired+`,
						"destination": {"env": "DB_URL"}
					}
				},
				"actions": {
					"io.cnab.status": {"modifies": false}
				},
				"outputs": {
					"status": {
						"definition": "text",
						"path": "/cnab/app/outputs/status",
						"applyTo": ["io.cnab.status"]
					}
				},
				"custom": {
					"io.cnab.dependencies": {
						"requires": {
							"db": {"bundle": "registry.example.com/shop/database"}
						}
					},
					"io.cnab.parameter-sources": {
						"db-url": {
							"priority": ["dependencies.output"],
							"sources": {
								"dependencies.output": {"dependency": "db", "name": "url"}
							}
						}
					}
				}
			}`))
			world.driver.RegisterProgram("registry.example.com/shop/store:1.0.0-installer", func(context.Context, driver.Operation, event.Sink) driver.Exit {
				return driver.Exit{Outputs: map[string][]byte{"status": []byte(`{"status":"Ready"}`)}}
			})
			shop := Stack{
				Manifest: decodeManifest(t, manifestWithStore),
				Records:  memory.New(nil),
			}
			_, err := world.engine.Up(t.Context(), shop, UpOptions{})
			if err != nil {
				t.Fatal(err)
			}
			changeStackRecords(t, world, shop, func(stackRecords *records.StackRecords) {
				delete(stackRecords.Installations["database"].Outputs, "url")
			})

			got := world.getStatusAnswer(t, shop, "store", manifest.CallerInputs{})
			if got != tc.expectedStatus {
				t.Errorf("expected %q, got %q", tc.expectedStatus, got)
			}
		})
	}
}

func TestPlanUpMissingRequiredParameter(t *testing.T) {
	world := newFakeWorld(t)
	pushForeignBundle(t, world, "store", "1.0.0", decodeBundleDocument(t, `{
		"definitions": {
			"text": {"type": "string"}
		},
		"parameters": {
			"size": {
				"definition": "text",
				"required": true,
				"destination": {"env": "SIZE"}
			}
		},
		"custom": {}
	}`))
	shop := Stack{
		Manifest: decodeManifest(t, manifestWithStore),
		Records:  memory.New(nil),
	}

	// The whole message is compared: it once had the problem twice.
	_, err := world.engine.PlanUp(t.Context(), shop, UpOptions{})
	const expectedError = "store: parameter size is required but was not provided"
	if err == nil || err.Error() != expectedError {
		t.Errorf("expected the error %q, got %v", expectedError, err)
	}
}
