package engine

import (
	"context"
	"encoding/base64"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/manifest"
	"github.com/sntns/nemo/next/pkg/orchestrator"
	"github.com/sntns/nemo/next/pkg/orchestrator/orchestratortest"
	"github.com/sntns/nemo/next/pkg/plugin"
	"github.com/sntns/nemo/next/pkg/records/memory"
	"github.com/sntns/nemo/next/pkg/target"
)

// What a killed run printed is read by the next command, which masks the secrets that it can
// still read, and warns about the others.
func TestMaskTheSecretsOfAKilledRun(t *testing.T) {
	const vaultManifest = `
schemaVersion: 1
name: shop
target:
  orchestrator: swarm
remote: docker://registry.example.com/shop/{{.Component}}:{{.Version}}
installations:
  - name: vault
    bundle:
      version: 1.0.0
    parameters:
      token: {value: t0k3n-t0k3n}
      unseal: {env: %s}
`
	// Given a vault with two secrets, and an upgrade that printed one of them before its nemo
	// was killed
	world := newFakeWorld(t)
	pushForeignBundle(t, world, "vault", "1.0.0", map[string]any{
		"definitions": map[string]any{
			"secret": map[string]any{"type": "string", "writeOnly": true},
		},
		"parameters": map[string]any{
			"token": map[string]any{
				"definition":  "secret",
				"destination": map[string]any{"env": "X"},
			},
			"unseal": map[string]any{
				"definition":  "secret",
				"destination": map[string]any{"env": "X"},
			},
		},
	})
	world.driver.RegisterProgram("registry.example.com/shop/vault:1.0.0-installer", func(context.Context, driver.Operation, event.Sink) driver.Exit {
		return driver.Exit{}
	})
	t.Setenv("UNSEAL", "s3sam3-s3sam3")
	backend := memory.New(nil)
	stack := Stack{Manifest: decodeManifest(t, fmt.Sprintf(vaultManifest, "UNSEAL")), RecordsBackend: backend}
	if _, err := world.engine.Up(t.Context(), stack, UpOptions{}); err != nil {
		t.Fatal(err)
	}
	recordKilledRun(t, world, backend, "vault", "1.0.0", "01KILLED", "upgrade")
	addRunObject(world, "vault", "01KILLED", "upgrade", driver.StateExited, driver.Exit{Code: 1, Message: "refused t0k3n-t0k3n"})

	// When a down can read only the token
	stackWithoutUnseal := Stack{Manifest: decodeManifest(t, fmt.Sprintf(vaultManifest, "UNSET_VARIABLE")), RecordsBackend: backend}
	if _, err := world.engine.Down(t.Context(), stackWithoutUnseal, DownOptions{}); err == nil {
		t.Fatal("expected an error: the uninstall needs the parameter unseal")
	}

	// Then the token is masked in the records, and a warning names unseal
	stackRecords, _, err := world.engine.GetRecords(t.Context(), stack)
	if err != nil {
		t.Fatal(err)
	}
	lastRun := stackRecords.Installations["vault"].LastRun()
	if lastRun.ID != "01KILLED" {
		t.Errorf("expected the killed run to be the last one, got %+v", lastRun)
	}
	if strings.Contains(lastRun.Message, "t0k3n") {
		t.Errorf("expected the token masked, got %q", lastRun.Message)
	}
	hasWarning := slices.ContainsFunc(world.events.Events(), func(emittedEvent event.Event) bool {
		return emittedEvent.Kind == event.Warning && strings.Contains(emittedEvent.Text, "unseal")
	})
	if !hasWarning {
		t.Errorf("expected a warning that names unseal, got %+v", world.events.Events())
	}
}

// remoteOrchestrator is the orchestrator of a Docker that is reached with a key.
type remoteOrchestrator struct {
	*orchestratortest.FakeOrchestrator
	access target.Access
}

func (o remoteOrchestrator) GetAccess(context.Context) (target.Access, error) {
	return o.access, nil
}

// The installer gets the key of the target, and prints it line by line: each line is masked.
func TestMaskTheKeyOfTheTarget(t *testing.T) {
	const (
		key     = "-----BEGIN PRIVATE KEY-----\nMC4CAQAwBQYDK2VwBCIE\n-----END PRIVATE KEY-----\n"
		keyLine = "MC4CAQAwBQYDK2VwBCIE"
		// keyPart must appear nowhere, even without the rest of the line.
		keyPart = "MC4"
	)
	// Given an installer that prints the key of the target, then fails with it
	world := newFakeWorld(t)
	world.engine.plugins.Orchestrators = orchestrator.Factories{
		"swarm": func(config plugin.Config) (orchestrator.Orchestrator, error) {
			return remoteOrchestrator{
				FakeOrchestrator: world.target.OpenStack(config.Stack),
				access:           target.NewDockerAccess(config.Endpoint),
			}, nil
		},
	}
	world.driver.RegisterProgram("registry.example.com/shop/database:16.2.0-installer", func(_ context.Context, operation driver.Operation, events event.Sink) driver.Exit {
		givenKey := string(operation.Access.Files[target.CertificatesPath+"/key.pem"])
		if givenKey != key {
			t.Errorf("expected the installer to get the key, got %q", givenKey)
		}
		for line := range strings.Lines(givenKey) {
			events.Emit(event.Event{Kind: event.Log, Text: "+ " + strings.TrimSpace(line)})
		}
		return driver.Exit{Code: 1, Message: "refused " + keyLine}
	})
	stack := Stack{Manifest: decodeManifest(t, manifestWithoutAPI)}
	stack.Manifest.Target.Host = "tcp://vm1:2376"
	stack.Manifest.Target.TLS = &manifest.TLS{Key: &manifest.Source{Key: "value", Value: key}}

	// When the stack goes up
	_, err := world.engine.Up(t.Context(), stack, UpOptions{})

	// Then the key is neither in the error nor in the events
	if err == nil {
		t.Fatal("expected an error: the installer failed")
	}
	if strings.Contains(err.Error(), keyPart) {
		t.Errorf("expected the key masked in the error, got %v", err)
	}
	for _, emittedEvent := range world.events.Events() {
		if emittedEvent.Kind == event.Log && emittedEvent.Text != "+ ****" {
			t.Errorf("expected the log line %q, got %q", "+ ****", emittedEvent.Text)
		}
		if strings.Contains(emittedEvent.Text, keyPart) {
			t.Errorf("expected the key masked in the text of an event, got %q", emittedEvent.Text)
		}
		if strings.Contains(emittedEvent.Reason, keyPart) {
			t.Errorf("expected the key masked in the reason of an event, got %q", emittedEvent.Reason)
		}
	}
}

// Porter takes a file in base64 and decodes it, and the tool that reads the file may print
// what it decoded: both forms are masked.
func TestMaskASecretFileOnceDecoded(t *testing.T) {
	const stackManifest = `
schemaVersion: 1
name: shop
target:
  orchestrator: swarm
remote: docker://registry.example.com/shop/{{.Component}}:{{.Version}}
installations:
  - name: keeper
    bundle:
      version: 1.0.0
    parameters:
      tfvars: s3cr3t-access-key
`
	// Given an installer that prints its secret file in both forms, then fails
	world := newFakeWorld(t)
	pushForeignBundle(t, world, "keeper", "1.0.0", map[string]any{
		"definitions": map[string]any{
			"file": map[string]any{"type": "string", "contentEncoding": "base64", "writeOnly": true},
		},
		"parameters": map[string]any{
			"tfvars": map[string]any{
				"definition":  "file",
				"destination": map[string]any{"path": "/cnab/app/tfvars"},
			},
		},
	})
	world.driver.RegisterProgram("registry.example.com/shop/keeper:1.0.0-installer", func(_ context.Context, operation driver.Operation, events event.Sink) driver.Exit {
		encodedFile := string(operation.Files["/cnab/app/tfvars"])
		decodedFile, err := base64.StdEncoding.DecodeString(encodedFile)
		if err != nil {
			t.Error(err)
		}
		if string(decodedFile) != "s3cr3t-access-key" {
			t.Errorf("expected the installer to get the secret, got %q", decodedFile)
		}
		events.Emit(event.Event{Kind: event.Log, Text: "given " + encodedFile + ", invalid value: " + string(decodedFile)})
		return driver.Exit{Code: 1}
	})

	// When the stack goes up
	stack := Stack{Manifest: decodeManifest(t, stackManifest), RecordsBackend: memory.New(nil)}
	if _, err := world.engine.Up(t.Context(), stack, UpOptions{}); err == nil {
		t.Fatal("expected an error: the installer failed")
	}

	// Then both forms are masked in its log
	var logLines []string
	for _, emittedEvent := range world.events.Events() {
		if emittedEvent.Kind == event.Log {
			logLines = append(logLines, emittedEvent.Text)
		}
	}
	if expected := []string{"given ****, invalid value: ****"}; !slices.Equal(logLines, expected) {
		t.Errorf("expected the log %q, got %q", expected, logLines)
	}
}
