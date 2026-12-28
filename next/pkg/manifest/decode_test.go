package manifest_test

import (
	"errors"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/manifest"
)

func TestDecode(t *testing.T) {
	stackManifest, err := decodeAndValidate(shopManifest)
	if err != nil {
		t.Fatal(err)
	}

	installation, ok := stackManifest.FindInstallation("api")
	if !ok {
		t.Fatal("expected api in the manifest")
	}
	address, err := stackManifest.BundleAddress(installation)
	if err != nil {
		t.Fatal(err)
	}
	if address != "docker://registry.example.com/shop/api:1.4.0" {
		t.Errorf("expected the address of api 1.4.0, got %q", address)
	}
	if installation.Parameters["api-key"].Source == nil {
		t.Errorf("expected a source for api-key, got %+v", installation.Parameters["api-key"])
	}
	if installation.Parameters["log-level"].Literal != "info" {
		t.Errorf("expected info for log-level, got %+v", installation.Parameters["log-level"])
	}
}

func TestDecodeInvalid(t *testing.T) {
	tests := []struct {
		name     string
		text     string
		expected string
	}{
		{
			name:     "no schema version",
			text:     "name: shop",
			expected: "schemaVersion is missing",
		},
		{
			name:     "newer schema version",
			text:     "schemaVersion: 2\nname: shop\nfuture: true",
			expected: "schemaVersion 2",
		},
		{
			name:     "unknown key",
			text:     "schemaVersion: 1\nname: shop\ntargets: {}",
			expected: "targets",
		},
		{
			name:     "second document",
			text:     "schemaVersion: 1\nname: shop\n---\ninstallations: [{name: api, bundle: {version: 1.4.0}}]",
			expected: "only one YAML document is allowed, but there is another one after ---",
		},
		{
			name:     "key written twice",
			text:     "schemaVersion: 1\nname: shop\nname: store",
			expected: "already defined",
		},
		{
			name:     "alias that contains itself",
			text:     "schemaVersion: 1\nname: shop\nparameters: &a {level: *a}",
			expected: "contains itself",
		},
		{
			name:     "override with another key than file",
			text:     "schemaVersion: 1\nname: shop\ninstallations: [{name: api, override: {file: api.yaml, version: 2}}]",
			expected: "installations[0].override: expected a compose document as a string, or {file: PATH}",
		},
		{
			name:     "override file that does not exist",
			text:     "schemaVersion: 1\nname: shop\ninstallations: [{name: api, override: {file: api.yaml}}]",
			expected: filepath.FromSlash("/srv/api.yaml"),
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := manifest.Decode([]byte(tc.text), "/srv")
			if !errors.Is(err, errdefs.ErrInvalid) {
				t.Fatalf("expected ErrInvalid, got %v", err)
			}
			if !strings.Contains(err.Error(), tc.expected) {
				t.Errorf("expected %q in the error, got %v", tc.expected, err)
			}
		})
	}
}

// A value is the text that is written in the file. It is never the number, the
// boolean or the date that YAML reads.
func TestDecodeKeepsWrittenValues(t *testing.T) {
	tests := []string{
		"5",
		"-5",
		"1.10",
		"1.0",
		"0755",
		"0x1F",
		"0o17",
		"1_000",
		"12000000000000000000000",
		"1e3",
		".5",
		".inf",
		"true",
		"True",
		"2026-01-01",
		"12:30:45",
		"yes",
	}
	for _, text := range tests {
		t.Run(text, func(t *testing.T) {
			stackManifest, err := decodeAndValidate("schemaVersion: 1\nname: shop\nparameters: {level: " + text + "}\ninstallations: [{name: api, bundle: {version: 1.4.0, repository: shop/api}, parameters: {level: " + text + "}}]\n")
			if err != nil {
				t.Fatal(err)
			}
			if stackManifest.Parameters["level"].Literal != text {
				t.Errorf("expected %q for the parameter of the stack, got %q", text, stackManifest.Parameters["level"].Literal)
			}
			if stackManifest.Installations[0].Parameters["level"].Literal != text {
				t.Errorf("expected %q for the parameter of api, got %q", text, stackManifest.Installations[0].Parameters["level"].Literal)
			}
		})
	}
}

// A string is the text that is written, even if YAML reads a number, a boolean or a
// date in it.
func TestDecodeKeepsWrittenStrings(t *testing.T) {
	for _, text := range []string{"1.40", "2026-12-01", "true", "0755", "7"} {
		t.Run(text, func(t *testing.T) {
			stackManifest, err := manifest.Decode([]byte(`
schemaVersion: 1
name: shop
target: {orchestrator: swarm, host: `+text+`}
credentials: [{name: token, source: {value: `+text+`}}]
installations: [{name: api, bundle: {version: `+text+`}, dependencies: {db: `+text+`}}]
`), "/stacks/shop")
			if err != nil {
				t.Fatal(err)
			}
			if stackManifest.Target.Host != text {
				t.Errorf("expected the host %q, got %q", text, stackManifest.Target.Host)
			}
			if stackManifest.Credentials[0].Source.Value != text {
				t.Errorf("expected the value %q for the credential, got %q", text, stackManifest.Credentials[0].Source.Value)
			}
			if stackManifest.Installations[0].Bundle.Version != text {
				t.Errorf("expected the version %q, got %q", text, stackManifest.Installations[0].Bundle.Version)
			}
			if stackManifest.Installations[0].Dependencies["db"] != text {
				t.Errorf("expected the dependency %q, got %q", text, stackManifest.Installations[0].Dependencies["db"])
			}
		})
	}
}

// The settings are decoded later by a plugin, which knows their types.
func TestDecodeKeepsWrittenSettings(t *testing.T) {
	stackManifest, err := decodeAndValidate(`
schemaVersion: 1
name: shop
target:
  orchestrator: kubernetes
  kubernetes: {namespace: 0755, release: 2026-01-01, version: 1.10, replicas: 3, ratio: 1e3, serial: 12000000000000000000000, enabled: True, quoted: "5", none: }
installations: []
`)
	if err != nil {
		t.Fatal(err)
	}
	const expected = `{"enabled":true,"namespace":"0755","none":null,"quoted":"5","ratio":1e3,"release":"2026-01-01","replicas":3,"serial":12000000000000000000000,"version":1.10}`
	settings := string(stackManifest.Target.Settings["kubernetes"])
	if settings != expected {
		t.Errorf("expected %s, got %s", expected, settings)
	}
}

func TestDecodeAliasesAndMergeKeys(t *testing.T) {
	stackManifest, err := decodeAndValidate(`
schemaVersion: 1
name: shop
target:
  orchestrator: kubernetes
  kubernetes: &settings
    kubeconfig: {path: &file kube/config}
installer:
  driver: kubernetes
  kubernetes:
    <<: *settings
    namespace: nemo
parameters: &shared
  level: &level 1.10
  token: &token {env: &variable TOKEN}
credentials:
  - {name: token, source: *token}
  - {name: vendor, source: {env: *variable}}
installations:
  - &api
    name: api
    bundle: &bundle {repository: shop/api, version: 1.4.0}
    parameters:
      <<: *shared
      level: debug
    dependencies: &dependencies {db: database}
  - name: web
    bundle: {<<: *bundle, version: 2.0.0}
    parameters:
      <<: [{level: info}, *shared]
      exact-level: *level
    dependencies: {<<: *dependencies, cache: api}
  - {<<: *api, name: database, dependencies: {}}
`)
	if err != nil {
		t.Fatal(err)
	}

	token := manifest.NewSourceValue("env", "TOKEN")
	expectedInstallations := []manifest.Installation{
		{
			Name:         "api",
			Bundle:       manifest.BundleRef{Repository: "shop/api", Version: "1.4.0"},
			Parameters:   map[string]manifest.Value{"level": manifest.NewLiteralValue("debug"), "token": token},
			Dependencies: map[string]string{"db": "database"},
		},
		{
			Name:   "web",
			Bundle: manifest.BundleRef{Repository: "shop/api", Version: "2.0.0"},
			Parameters: map[string]manifest.Value{
				"level":       manifest.NewLiteralValue("info"),
				"token":       token,
				"exact-level": manifest.NewLiteralValue("1.10"),
			},
			Dependencies: map[string]string{"db": "database", "cache": "api"},
		},
		{
			Name:         "database",
			Bundle:       manifest.BundleRef{Repository: "shop/api", Version: "1.4.0"},
			Parameters:   map[string]manifest.Value{"level": manifest.NewLiteralValue("debug"), "token": token},
			Dependencies: map[string]string{},
		},
	}
	if !reflect.DeepEqual(stackManifest.Installations, expectedInstallations) {
		t.Errorf("expected installations %+v, got %+v", expectedInstallations, stackManifest.Installations)
	}
	expectedCredentials := []manifest.Credential{
		{Name: "token", Source: *token.Source},
		{Name: "vendor", Source: *token.Source},
	}
	if !reflect.DeepEqual(stackManifest.Credentials, expectedCredentials) {
		t.Errorf("expected credentials %+v, got %+v", expectedCredentials, stackManifest.Credentials)
	}
	expectedSettings := `{"kubeconfig":{"path":` + strconv.Quote(filepath.FromSlash("/stacks/shop/kube/config")) + `},"namespace":"nemo"}`
	settings := string(stackManifest.Installer.Settings["kubernetes"])
	if settings != expectedSettings {
		t.Errorf("expected settings %s, got %s", expectedSettings, settings)
	}
}

// The error says once what to do for the whole file.
func TestDecodeManifestOfNemo021(t *testing.T) {
	const message = "schemaVersion is missing: add schemaVersion: 1. If nemo 0.21 or earlier installed this stack, first run nemo down with that version"
	tests := []struct {
		name     string
		text     string
		expected string
	}{
		{
			name:     "keys under target.configuration",
			text:     "name: shop\ntarget: {orchestrator: swarm, configuration: {host: a}}\nparamters: {}",
			expected: message + ". Then move the keys of target.configuration under target",
		},
		{
			name:     "no target",
			text:     "name: shop\n",
			expected: message,
		},
		{
			name:     "empty file",
			text:     "",
			expected: message,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := decodeAndValidate(tc.text)
			if err == nil || err.Error() != tc.expected {
				t.Errorf("expected %q, got %v", tc.expected, err)
			}
		})
	}
}
