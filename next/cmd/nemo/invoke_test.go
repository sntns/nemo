package main

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"testing"

	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/event"
)

const vaultYAML = `schemaVersion: 1
name: shop
target: {orchestrator: swarm}
installations:
  - name: vault
    bundle: {repository: vendor.example.com/vault, version: 2.3.0}
    credentials: [{name: token, source: {env: VAULT_TOKEN}}]
`

// installVault installs vault, a bundle with custom actions, and returns the
// path of its manifest.
func (env *testEnv) installVault() string {
	env.t.Helper()
	env.t.Setenv("VAULT_TOKEN", "s3cr3t")
	env.pushBundle("docker://vendor.example.com/vault", "2.3.0", newVaultBundle())
	env.handleVault(driver.Exit{})
	vaultFile := env.writeFile("shop.yaml", vaultYAML)
	env.mustRun("up", "-f", vaultFile)
	return vaultFile
}

// handleVault sets what the installer of vault prints and returns.
func (env *testEnv) handleVault(exit driver.Exit, lines ...string) {
	env.handleInstaller("vault", func(_ context.Context, _ driver.Operation, events event.Sink) driver.Exit {
		for _, line := range lines {
			events.Emit(event.Event{Kind: event.Log, Text: line})
		}
		return exit
	})
}

func newVaultBundle() map[string]any {
	return map[string]any{
		"description": "Keeps secrets",
		"definitions": map[string]any{
			"text":   map[string]any{"type": "string"},
			"secret": map[string]any{"type": "string", "writeOnly": true},
			"size":   map[string]any{"type": "string", "default": "small", "enum": []any{"small", "large"}},
			"port":   map[string]any{"type": "integer", "minimum": 1024},
		},
		"parameters": map[string]any{
			"size": map[string]any{
				"definition":  "size",
				"destination": map[string]any{"env": "SIZE"},
				"description": "How much it keeps",
			},
			"port": map[string]any{
				"definition":  "port",
				"destination": map[string]any{"env": "PORT"},
				"applyTo":     []any{"seal"},
			},
		},
		"credentials": map[string]any{"token": map[string]any{
			"env":         "TOKEN",
			"required":    true,
			"description": "Of its administrator",
		}},
		"actions": map[string]any{
			"seal":           map[string]any{"modifies": true, "description": "Close it until its keys are given again"},
			"io.cnab.log":    map[string]any{},
			"io.cnab.help":   map[string]any{"stateless": true},
			"io.cnab.status": map[string]any{},
		},
		"outputs": map[string]any{
			"receipt": map[string]any{
				"definition": "text",
				"path":       "/cnab/app/outputs/receipt",
				"applyTo":    []any{"seal"},
			},
			"key": map[string]any{
				"definition": "secret",
				"path":       "/cnab/app/outputs/key",
				"applyTo":    []any{"seal"},
			},
		},
		"images": map[string]any{"server": map[string]any{"image": "vendor.example.com/vault-server:2.3.0", "imageType": "docker"}},
	}
}

func TestInstallationInvokeOutput(t *testing.T) {
	env := newTestEnv(t)
	vaultFile := env.installVault()

	// The action prints on stdout, without its secrets nor its terminal codes.
	env.handleVault(driver.Exit{}, "started with s3cr3t", "\x1b[2Jready")
	logs := env.mustRun("installation", "invoke", "vault", "io.cnab.log", "-f", vaultFile)
	if expected := "started with ****\nready\n"; logs.stdout != expected {
		t.Errorf("expected %q, got %q", expected, logs.stdout)
	}
	assertContains(t, logs.stderr, "vault: io.cnab.log done")
	assertNotContains(t, logs.stderr, "started with")

	jsonProgress := env.mustRun("installation", "invoke", "vault", "io.cnab.log", "-f", vaultFile, "--progress", "json")
	assertContains(t, jsonProgress.stdout, "started with ****\n")
	assertContains(t, jsonProgress.stderr, `"kind":"log"`, `"text":"started with ****"`)

	env.handleVault(driver.Exit{Outputs: map[string][]byte{
		"receipt": []byte("sealed by ana"),
		"key":     []byte("k3y"),
	}}, "sealing")
	seal := env.mustRun("installation", "invoke", "vault", "seal", "-f", vaultFile)
	if expected := "sealing\nOUTPUT   VALUE\nkey      (sensitive)\nreceipt  sealed by ana\n"; seal.stdout != expected {
		t.Errorf("expected %q, got %q", expected, seal.stdout)
	}

	jsonSeal := env.mustRun("installation", "invoke", "vault", "seal", "-f", vaultFile, "--format", "json")
	var result struct {
		Installation string
		Action       string
		Outputs      map[string]string
	}
	err := json.Unmarshal([]byte(jsonSeal.stdout), &result)
	if err != nil || result.Installation != "vault" || result.Action != "seal" || result.Outputs["key"] != "k3y" {
		t.Errorf("expected the seal of vault with its key, got %+v, %v", result, err)
	}
	env.mustFail("vault: bundle vendor.example.com/vault:2.3.0 does not declare the action unseal (declared actions: io.cnab.help, io.cnab.log, io.cnab.status, seal)", "installation", "invoke", "vault", "unseal", "-f", vaultFile)
}

func TestInstallationInvokeStatus(t *testing.T) {
	env := newTestEnv(t)
	vaultFile := env.installVault()
	status := `{"status": "Failed", "message": "1 of 2 is down", "components": {
		"server": {"status": "Failed", "message": "0/1 running"}, "proxy": {"status": "Ready"}}}`
	env.handleVault(driver.Exit{Outputs: map[string][]byte{"status": []byte(status)}})
	result := env.mustRun("installation", "invoke", "vault", "io.cnab.status", "-f", vaultFile)
	if expected := "Failed: 1 of 2 is down\nserver Failed: 0/1 running\n"; result.stdout != expected {
		t.Errorf("expected %q, got %q", expected, result.stdout)
	}
}

func TestInstallationRuns(t *testing.T) {
	env := newTestEnv(t)
	vaultFile := env.installVault()
	env.handleVault(driver.Exit{Code: 3, Message: "the installer exited with code 3"}, "no quorum")
	env.mustFail("vault: seal failed: the installer exited with code 3", "installation", "invoke", "vault", "seal", "-f", vaultFile)
	env.handleVault(driver.Exit{})
	// An action that modifies nothing is not recorded.
	env.mustRun("installation", "invoke", "vault", "io.cnab.log", "-f", vaultFile)
	env.mustRun("down", "-f", vaultFile)

	result := env.mustRun("installation", "runs", "vault", "-f", vaultFile)
	const expected = `STARTED              ACTION     VERSION  RESULT     TOOK  TARGET      MESSAGE
2026-12-22 12:03:04  install    2.3.0    succeeded  0s    swarm:k2x9
2026-12-22 12:03:04  seal       2.3.0    failed     0s    swarm:k2x9  the installer exited with code 3
2026-12-22 12:03:04  uninstall  2.3.0    succeeded  0s    swarm:k2x9
`
	stdout := regexp.MustCompile(`\d\d:\d\d:\d\d`).ReplaceAllString(result.stdout, "12:03:04")
	if stdout != expected || result.stderr != "" {
		t.Errorf("expected\n%s\nand an empty stderr, got\n%s\nand %q", expected, stdout, result.stderr)
	}
	byName := env.mustRun("installation", "runs", "vault", "--stack", "shop").stdout
	if byName != result.stdout {
		t.Errorf("expected the same runs without the manifest, got %q", byName)
	}
	assertContains(t, env.mustRun("installation", "runs", "vault", "-f", vaultFile, "--format", "json").stdout, `"action": "seal"`, `"status": "failed"`)
	env.mustFail("installation vualt not found in the records of stack shop", "installation", "runs", "vualt", "-f", vaultFile)
	env.mustFail("stack shpo not found: to list the stacks, run nemo stack ls", "installation", "runs", "vault", "--stack", "shpo")
	assertNotContains(t, result.stdout+strings.Join(env.modifyingActions(), " "), env.home)
}

func TestBundleInspect(t *testing.T) {
	env := newTestEnv(t)
	env.installVault()
	operationCount := len(env.driver.Operations())

	result := env.mustRun("bundle", "inspect", "docker://vendor.example.com/vault:2.3.0")
	const expected = `Name:         vault
Version:      2.3.0
Description:  Keeps secrets
Digest:       DIGEST
Installer:    registry.example.com/installers/vault:1

PARAMETER  TYPE     REQUIRED  DEFAULT  ALLOWED       ACTIONS  DESCRIPTION
port       integer  no                 minimum 1024  seal
size       string   no        small    small, large  all      How much it keeps

CREDENTIAL  REQUIRED  ACTIONS  DESCRIPTION
token       yes       all      Of its administrator

OUTPUT   TYPE    SENSITIVE  ACTIONS  DESCRIPTION
key      string  yes        seal
receipt  string  no         seal

ACTION          MODIFIES  STATELESS  DESCRIPTION
io.cnab.help    no        yes
io.cnab.log     no        no
io.cnab.status  no        no
seal            yes       no         Close it until its keys are given again

IMAGE   REFERENCE
server  vendor.example.com/vault-server:2.3.0
`
	stdout := regexp.MustCompile(`sha256:[0-9a-f]+`).ReplaceAllString(result.stdout, "DIGEST")
	if stdout != expected || result.stderr != "" {
		t.Errorf("expected\n%s\nand an empty stderr, got\n%s\nand %q", expected, stdout, result.stderr)
	}
	assertContains(t, env.mustRun("bundle", "inspect", "registry.example.com/shop/api:1.4.0").stdout, "DEPENDENCY  BUNDLE", "db          registry.example.com/shop/database", "output url of db")
	assertContains(t, env.mustRun("bundle", "inspect", "docker://vendor.example.com/vault:2.3.0", "--format", "json").stdout, `"name": "vault"`, `"enum": [`)

	// A bundle cannot forge lines of the output with its version or names.
	env.pushBundle("docker://vendor.example.com/sly", "1.0.0\nDigest: sha256:forged", map[string]any{
		"definitions": map[string]any{"text": map[string]any{"type": "string"}},
		"parameters":  map[string]any{"size\nlevel\tstring": map[string]any{"definition": "text", "destination": map[string]any{"env": "SIZE"}}},
	})
	forged := env.mustRun("bundle", "inspect", "docker://vendor.example.com/sly:1.0.0\nDigest: sha256:forged").stdout
	if strings.Contains(forged, "\nDigest: sha256:forged") || strings.Contains(forged, "\nlevel") {
		t.Errorf("expected no line added by the bundle, got:\n%s", forged)
	}

	env.mustFail("vendor.example.com/vualt:1", "bundle", "inspect", "vendor.example.com/vualt:1")
	env.pushBundle(env.writeFile("tool", "a bundle.json"), "1.0.0", map[string]any{})
	t.Chdir(env.dir)
	assertContains(t, env.mustRun("bundle", "inspect", "tool").stdout, "Name:       tool")

	if installerRuns := len(env.driver.Operations()) - operationCount; installerRuns > 0 {
		t.Errorf("expected no installer to run, got %d", installerRuns)
	}
}
