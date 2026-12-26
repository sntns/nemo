package engine

import (
	"context"
	"strings"
	"testing"

	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/records/memory"
)

func TestUpRecordsALargeBinaryOutput(t *testing.T) {
	world := newFakeWorld(t)
	largeOutput := strings.Repeat("\xff\x00", 1<<19)
	world.driver.RegisterProgram("registry.example.com/shop/database:16.2.0-installer", func(context.Context, driver.Operation, event.Sink) driver.Exit {
		return driver.Exit{Outputs: map[string][]byte{"url": []byte(largeOutput)}}
	})
	stack := Stack{Manifest: decodeManifest(t, manifestWithoutAPI)}
	if _, err := world.engine.Up(t.Context(), stack, UpOptions{}); err != nil {
		t.Fatal(err)
	}

	stackRecords, _, err := world.engine.GetRecords(t.Context(), stack)
	if err != nil {
		t.Fatal(err)
	}
	recordedOutput := stackRecords.ListOutputs()["database"]["url"]
	if recordedOutput != largeOutput {
		t.Errorf("expected the %d bytes of the output, got %d bytes that differ", len(largeOutput), len(recordedOutput))
	}
}

// api takes the output url of database. An url that an earlier run of database wrote is not
// given to api once database no longer writes it.
func TestUpWithoutAnOutputThatAnInstallationNeeds(t *testing.T) {
	tests := []struct {
		name string
		// change makes the next run of database write no url.
		change func(t *testing.T, world *fakeWorld, shop Stack)
	}{
		{
			name: "new version without this output",
			change: func(t *testing.T, world *fakeWorld, shop Stack) {
				world.bundles.pushBundle(t, "database", "17.0.0", map[string]any{
					"definitions": map[string]any{
						"text": map[string]any{"type": "string"},
					},
					"outputs": map[string]any{
						"dsn": map[string]any{"definition": "text", "path": "/cnab/app/outputs/dsn"},
					},
				})
				world.driver.RegisterProgram("registry.example.com/shop/database:17.0.0-installer", func(context.Context, driver.Operation, event.Sink) driver.Exit {
					return driver.Exit{Outputs: map[string][]byte{"dsn": []byte("host=db")}}
				})
				shop.Manifest.Installations[0].Bundle.Version = "17.0.0"
			},
		},
		{
			name: "new install that does not write it",
			change: func(t *testing.T, world *fakeWorld, shop Stack) {
				if _, err := world.engine.Down(t.Context(), shop, DownOptions{}); err != nil {
					t.Fatal(err)
				}
				world.driver.RegisterProgram("registry.example.com/shop/database:16.2.0-installer", func(context.Context, driver.Operation, event.Sink) driver.Exit {
					return driver.Exit{}
				})
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// Given a database that wrote its url, and no longer does
			world := newFakeWorld(t)
			shop := Stack{Manifest: decodeManifest(t, shopManifest), RecordsBackend: memory.New(nil)}
			if _, err := world.engine.Up(t.Context(), shop, UpOptions{}); err != nil {
				t.Fatal(err)
			}
			tc.change(t, world, shop)
			runCountBefore := len(world.driver.Operations())

			// When the stack goes up, then only database runs
			_, err := world.engine.Up(t.Context(), shop, UpOptions{})
			if err == nil {
				t.Fatal("expected an error: api has no url")
			}
			expectedError := "api: required values are missing after the dependencies ran: parameter db-url from an output of database"
			if !strings.Contains(err.Error(), expectedError) {
				t.Errorf("expected the error %q, got %v", expectedError, err)
			}
			actions := world.listActions()[runCountBefore:]
			if len(actions) != 1 {
				t.Fatalf("expected one run, got %v", actions)
			}
			if !strings.HasSuffix(actions[0], " database") {
				t.Errorf("expected a run of database, got %s", actions[0])
			}

			// When only api goes up, then its plan is refused
			_, err = world.engine.PlanUp(t.Context(), shop, UpOptions{Installations: []string{"api"}})
			if err == nil {
				t.Fatal("expected an error: api has no url")
			}
			expectedError = "api: parameter db-url takes an output of database, but this output is not in the records"
			if !strings.Contains(err.Error(), expectedError) {
				t.Errorf("expected the error %q, got %v", expectedError, err)
			}
		})
	}
}
