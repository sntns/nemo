package engine

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/manifest"
	"github.com/sntns/nemo/next/pkg/plan"
	"github.com/sntns/nemo/next/pkg/plan/plantest"
	"github.com/sntns/nemo/next/pkg/records/memory"
)

// The parameter namespace is given to an install and to an uninstall, not to an upgrade. The
// uninstall still gets it after an upgrade that did not.
func TestUninstallGetsTheInputsOfTheInstall(t *testing.T) {
	keeperDocument := func(hasNamespace bool) map[string]any {
		parameters := map[string]any{
			"password": map[string]any{
				"definition":  "secret",
				"destination": map[string]any{"env": "PASSWORD"},
			},
		}
		if hasNamespace {
			parameters["namespace"] = map[string]any{
				"definition":  "text",
				"destination": map[string]any{"env": "NAMESPACE"},
				"applyTo":     []any{"install", "uninstall"},
				"required":    true,
			}
		}
		return map[string]any{
			"definitions": map[string]any{
				"text":   map[string]any{"type": "string"},
				"secret": map[string]any{"type": "string", "writeOnly": true, "default": "changeme"},
			},
			"parameters": parameters,
		}
	}
	tests := []struct {
		name string
		// isNamespaceInFirstVersion is true if keeper 1.0.0 has the parameter namespace too.
		// keeper 2.0.0 always has it.
		isNamespaceInFirstVersion bool
		expectedRuns              []string
	}{
		{
			name:                      "both versions have the parameter",
			isNamespaceInFirstVersion: true,
			expectedRuns: []string{
				"install 1.0.0: namespace prod, password changeme",
				"upgrade 2.0.0: namespace , password changeme",
				"uninstall 2.0.0: namespace prod, password changeme",
			},
		},
		{
			name: "only the second version has the parameter",
			expectedRuns: []string{
				"install 1.0.0: namespace , password changeme",
				"upgrade 2.0.0: namespace , password changeme",
				"uninstall 2.0.0: namespace prod, password changeme",
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// Given the two versions of keeper
			world := newFakeWorld(t)
			pushForeignBundle(t, world, "keeper", "1.0.0", keeperDocument(tc.isNamespaceInFirstVersion))
			pushForeignBundle(t, world, "keeper", "2.0.0", keeperDocument(true))
			var runs []string
			for _, version := range []string{"1.0.0", "2.0.0"} {
				world.driver.RegisterProgram("registry.example.com/shop/keeper:"+version+"-installer", func(_ context.Context, operation driver.Operation, _ event.Sink) driver.Exit {
					namespace := operation.Environment["NAMESPACE"]
					password := operation.Environment["PASSWORD"]
					runs = append(runs, fmt.Sprintf("%s %s: namespace %s, password %s", operation.Action, version, namespace, password))
					return driver.Exit{}
				})
			}
			recordsStore := memory.New(nil)
			firstStack := newKeeperStack(t, "1.0.0", recordsStore)
			firstStack.Manifest.Installations[0].Parameters = nil
			if tc.isNamespaceInFirstVersion {
				firstStack.Manifest.Installations[0].Parameters = map[string]manifest.Value{"namespace": manifest.NewLiteralValue("prod")}
			}
			secondStack := newKeeperStack(t, "2.0.0", recordsStore)
			secondStack.Manifest.Installations[0].Parameters = map[string]manifest.Value{"namespace": manifest.NewLiteralValue("prod")}

			// When it is installed, upgraded, then uninstalled
			if _, err := world.engine.Up(t.Context(), firstStack, UpOptions{}); err != nil {
				t.Fatal(err)
			}
			if _, err := world.engine.Up(t.Context(), secondStack, UpOptions{}); err != nil {
				t.Fatal(err)
			}
			upPlan, err := world.engine.PlanUp(t.Context(), secondStack, UpOptions{Policy: plan.PolicyOnChange})
			if err != nil {
				t.Fatal(err)
			}
			if nodes := plantest.FormatNodes(upPlan); len(nodes) > 0 {
				t.Errorf("expected nothing to do after the upgrade, got %q", nodes)
			}
			if _, err := world.engine.Down(t.Context(), secondStack, DownOptions{}); err != nil {
				t.Fatal(err)
			}

			// Then the uninstall has the namespace
			if !slices.Equal(runs, tc.expectedRuns) {
				t.Errorf("expected the runs %q, got %q", tc.expectedRuns, runs)
			}
		})
	}
}

// The records have a digest of a sensitive parameter, not its value. Once the manifest no
// longer gives it, an uninstall must not run with the default of the bundle instead.
func TestUninstallWithoutASensitiveParameterOfTheInstall(t *testing.T) {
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
      token: s3cr3t-unseal-token
`
	const emptyManifest = `
schemaVersion: 1
name: shop
target:
  orchestrator: swarm
remote: docker://registry.example.com/shop/{{.Component}}:{{.Version}}
installations: []
`
	// Given a vault that was installed with a token
	world := newFakeWorld(t)
	world.bundles.pushBundle(t, "vault", "1.0.0", map[string]any{
		"definitions": map[string]any{
			"secret": map[string]any{"type": "string", "default": "", "writeOnly": true},
		},
		"parameters": map[string]any{
			"token": map[string]any{
				"definition":  "secret",
				"destination": map[string]any{"env": "TOKEN"},
			},
		},
	})
	world.driver.RegisterProgram("registry.example.com/shop/vault:1.0.0-installer", func(context.Context, driver.Operation, event.Sink) driver.Exit {
		return driver.Exit{}
	})
	if _, err := world.engine.Up(t.Context(), Stack{Manifest: decodeManifest(t, vaultManifest)}, UpOptions{}); err != nil {
		t.Fatal(err)
	}
	stackRecords, _, err := world.engine.GetRecords(t.Context(), Stack{Manifest: decodeManifest(t, vaultManifest)})
	if err != nil {
		t.Fatal(err)
	}
	recordedToken := stackRecords.Installations["vault"].Inputs.Parameters["token"]
	if recordedToken.Value != nil {
		t.Fatalf("expected no value of the token in the records, got %+v", recordedToken)
	}
	if recordedToken.Digest == "" {
		t.Fatalf("expected a digest of the token in the records, got %+v", recordedToken)
	}

	// When the manifest has neither the vault nor its token
	_, upError := world.engine.Up(t.Context(), Stack{Manifest: decodeManifest(t, emptyManifest)}, UpOptions{})

	// Then the vault is not uninstalled with another token
	for _, operation := range world.driver.Operations() {
		if operation.Action == "uninstall" && operation.Environment["TOKEN"] != "s3cr3t-unseal-token" {
			t.Errorf("expected no uninstall without the token of the install, got TOKEN=%q; the up gave %v", operation.Environment["TOKEN"], upError)
		}
	}
	if upError == nil {
		t.Error("expected an error that names the missing token")
	}
}
