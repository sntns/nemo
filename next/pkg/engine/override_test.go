package engine

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/plan"
	"github.com/sntns/nemo/next/pkg/records/memory"
)

// manifestWithProxy has one installation, proxy. A test adds its override and its inputs
// at the end.
const manifestWithProxy = `
schemaVersion: 1
name: shop
target:
  orchestrator: swarm
remote: docker://registry.example.com/shop/{{.Component}}:{{.Version}}
installations:
  - name: proxy
    bundle:
      version: 2.0.0
`

// proxyOverrideYAML adds a network and a secret to the service of the bundle. The value of
// the secret is the credential tls-key.
const proxyOverrideYAML = `
    override: |
      services: {proxy: {networks: [edge], secrets: [tls]}}
      networks: {edge: {name: edge}}
      secrets: {tls: {environment: TLS_KEY}}
`

const proxyCredentialYAML = `
    credentials:
      - name: tls-key
        source:
          env: KEY_OF_THE_PROXY
`

// newWorldWithProxy returns a world with a bundle that nemo built.
func newWorldWithProxy(t *testing.T) *fakeWorld {
	t.Helper()
	world := newFakeWorld(t)
	world.bundles.pushBundle(t, "proxy", "2.0.0", decodeBundleDocument(t, `{
		"definitions": {
			"text": {"type": "string"}
		},
		"parameters": {
			"nemo-override": {
				"definition": "text",
				"destination": {"env": "NEMO_OVERRIDE"}
			},
			"domain": {
				"definition": "text",
				"destination": {"env": "DOMAIN"}
			}
		},
		"credentials": {
			"nemo-credentials": {
				"env": "NEMO_CREDENTIALS",
				"applyTo": ["install", "upgrade"]
			}
		}
	}`))
	world.driver.RegisterProgram("registry.example.com/shop/proxy:2.0.0-installer", func(context.Context, driver.Operation, event.Sink) driver.Exit {
		return driver.Exit{}
	})
	return world
}

func TestUpOverrideWithoutCredential(t *testing.T) {
	world := newWorldWithProxy(t)
	shop := Stack{
		Manifest: decodeManifest(t, manifestWithProxy+proxyOverrideYAML),
		Records:  memory.New(nil),
	}
	_, err := world.engine.Up(t.Context(), shop, UpOptions{})
	if err == nil || !strings.Contains(err.Error(), "tls-key") {
		t.Errorf("expected an error that names tls-key, got %v", err)
	}
	if got := world.listActions(); len(got) > 0 {
		t.Errorf("expected no installer run, got %v", got)
	}
}

func TestUpAndDownWithOverride(t *testing.T) {
	const keyOfTheProxy = "k3y\n\"of\" the proxy"
	t.Setenv("KEY_OF_THE_PROXY", keyOfTheProxy)
	world := newWorldWithProxy(t)
	shop := Stack{
		Manifest: decodeManifest(t, manifestWithProxy+proxyOverrideYAML+proxyCredentialYAML),
		Records:  memory.New(nil),
	}

	// The install has the override and its secret, and its network is on the target.
	_, err := world.engine.Up(t.Context(), shop, UpOptions{})
	if err != nil {
		t.Fatal(err)
	}
	installEnvironment := world.getLastEnvironment(t, "install proxy")
	const expectedOverride = "secrets: {tls: {environment: TLS_KEY}}"
	if got := installEnvironment["NEMO_OVERRIDE"]; !strings.Contains(got, expectedOverride) {
		t.Errorf("expected an override with %q, got %q", expectedOverride, got)
	}
	var secrets map[string]string
	err = json.Unmarshal([]byte(installEnvironment["NEMO_CREDENTIALS"]), &secrets)
	if err != nil {
		t.Fatal(err)
	}
	expectedSecrets := map[string]string{"TLS_KEY": keyOfTheProxy}
	if !maps.Equal(secrets, expectedSecrets) {
		t.Errorf("expected the secrets %q, got %q", expectedSecrets, secrets)
	}
	if !world.target.HasNetwork("edge") {
		t.Error("expected the network edge on the target")
	}

	// The uninstall has the override of the install, whatever the manifest says since, and
	// needs none of its secrets.
	shop.Manifest = decodeManifest(t, manifestWithProxy+`
    override: |
      services: {proxy: {init: true}}
`)
	_, err = world.engine.Down(t.Context(), shop, DownOptions{})
	if err != nil {
		t.Fatal(err)
	}
	uninstallEnvironment := world.getLastEnvironment(t, "uninstall proxy")
	if got := uninstallEnvironment["NEMO_OVERRIDE"]; !strings.Contains(got, "TLS_KEY") {
		t.Errorf("expected the override of the install, got %q", got)
	}
	if got := uninstallEnvironment["NEMO_CREDENTIALS"]; got != "" {
		t.Errorf("expected no secret, got %q", got)
	}
	if world.target.HasNetwork("edge") {
		t.Error("expected the network edge removed")
	}
}

func TestPlanUpOnChangeWithOverride(t *testing.T) {
	overrideWithInit := strings.Replace(proxyOverrideYAML, "secrets: [tls]", "secrets: [tls], init: true", 1)
	tests := []struct {
		name           string
		manifestYAML   string
		keyOfTheProxy  string
		expectedCauses []string
	}{
		{
			name:          "no change",
			manifestYAML:  manifestWithProxy + proxyOverrideYAML + proxyCredentialYAML,
			keyOfTheProxy: "k3y",
		},
		{
			name:           "changed override",
			manifestYAML:   manifestWithProxy + overrideWithInit + proxyCredentialYAML,
			keyOfTheProxy:  "k3y",
			expectedCauses: []string{"installation:proxy: override changed"},
		},
		{
			name:           "changed credential",
			manifestYAML:   manifestWithProxy + proxyOverrideYAML + proxyCredentialYAML,
			keyOfTheProxy:  "another",
			expectedCauses: []string{"installation:proxy: credential tls-key changed"},
		},
		{
			// The proxy was on the network edge alone.
			name:          "removed override",
			manifestYAML:  manifestWithProxy,
			keyOfTheProxy: "k3y",
			expectedCauses: []string{
				"network:shop_default: missing",
				"installation:proxy: override changed",
				"installation:proxy: credential tls-key changed",
				"installation:proxy: network shop_default changed",
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("KEY_OF_THE_PROXY", "k3y")
			world := newWorldWithProxy(t)
			shop := Stack{
				Manifest: decodeManifest(t, manifestWithProxy+proxyOverrideYAML+proxyCredentialYAML),
				Records:  memory.New(nil),
			}
			_, err := world.engine.Up(t.Context(), shop, UpOptions{})
			if err != nil {
				t.Fatal(err)
			}

			t.Setenv("KEY_OF_THE_PROXY", tc.keyOfTheProxy)
			shop.Manifest = decodeManifest(t, tc.manifestYAML)
			nextPlan, err := world.engine.PlanUp(t.Context(), shop, UpOptions{Policy: plan.PolicyOnChange})
			if err != nil {
				t.Fatal(err)
			}
			var causes []string
			for _, node := range nextPlan.Nodes {
				for _, cause := range node.Causes {
					causes = append(causes, node.ID+": "+cause.String())
				}
			}
			if !slices.Equal(causes, tc.expectedCauses) {
				t.Errorf("expected the causes %q, got %q", tc.expectedCauses, causes)
			}
		})
	}
}

// What gill would refuse is refused before it runs.
func TestUpInvalidOverride(t *testing.T) {
	t.Setenv("KEYSTORE", "\xfe\xed\xfe\xed")
	tests := []struct {
		name          string
		overrideYAML  string
		expectedError string
	}{
		{
			name:          "misspelled key",
			overrideYAML:  "    override: 'services: {proxy: {enviroment: {A: b}}}'\n",
			expectedError: "proxy: override: ",
		},
		{
			name:          "undeclared secret",
			overrideYAML:  "    override: 'services: {proxy: {secrets: [tls]}}'\n",
			expectedError: "proxy: override: ",
		},
		{
			name:          "secret from a file",
			overrideYAML:  "    override: 'secrets: {tls: {file: tls.key}}'\n",
			expectedError: "proxy: override: secrets.tls.file: ",
		},
		{
			name: "credential that is not a text",
			overrideYAML: "    override: 'secrets: {tls: {environment: KEYSTORE}}'\n" +
				"    credentials: [{name: keystore, source: {env: KEYSTORE}}]\n",
			expectedError: "proxy: credential keystore is not valid UTF-8 text",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if runtime.GOOS == "windows" && strings.Contains(tc.overrideYAML, "KEYSTORE") {
				t.Skip("a variable of Windows is always a text")
			}
			world := newWorldWithProxy(t)
			shop := Stack{
				Manifest: decodeManifest(t, manifestWithProxy+tc.overrideYAML),
				Records:  memory.New(nil),
			}
			_, err := world.engine.Up(t.Context(), shop, UpOptions{})
			if !errors.Is(err, errdefs.ErrInvalid) {
				t.Fatalf("expected ErrInvalid, got %v", err)
			}
			if !strings.HasPrefix(err.Error(), tc.expectedError) {
				t.Errorf("expected the error %q, got %v", tc.expectedError, err)
			}
			if got := world.listActions(); len(got) > 0 {
				t.Errorf("expected no installer run, got %v", got)
			}
		})
	}
}

// The override and its secrets reach gill by a parameter and a credential of the bundle.
// A manifest cannot give them, and a person does not see them.
func TestPlanUpInputsReservedForNemo(t *testing.T) {
	tests := []struct {
		name          string
		inputsYAML    string
		expectedError string
	}{
		{
			name:          "parameter of nemo",
			inputsYAML:    "    parameters: {nemo-override: x}\n",
			expectedError: "proxy: parameter nemo-override is reserved for nemo",
		},
		{
			name:          "credential of nemo",
			inputsYAML:    "    credentials: [{name: nemo-credentials, source: {value: x}}]\n",
			expectedError: "proxy: credential nemo-credentials is reserved for nemo",
		},
		{
			name:          "credential without an override",
			inputsYAML:    "    credentials: [{name: tls-key, source: {value: x}}]\n",
			expectedError: "proxy: credential tls-key is not declared by bundle",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			world := newWorldWithProxy(t)
			shop := Stack{
				Manifest: decodeManifest(t, manifestWithProxy+tc.inputsYAML),
				Records:  memory.New(nil),
			}
			_, err := world.engine.PlanUp(t.Context(), shop, UpOptions{})
			if !errors.Is(err, errdefs.ErrInvalid) {
				t.Fatalf("expected ErrInvalid, got %v", err)
			}
			if !strings.HasPrefix(err.Error(), tc.expectedError) {
				t.Errorf("expected the error %q, got %v", tc.expectedError, err)
			}
			if got := world.listActions(); len(got) > 0 {
				t.Errorf("expected no installer run, got %v", got)
			}
		})
	}
}

func TestInspectBundleHidesInputsReservedForNemo(t *testing.T) {
	world := newWorldWithProxy(t)
	bundleInfo, err := world.engine.InspectBundle(t.Context(), "docker://registry.example.com/shop/proxy:2.0.0")
	if err != nil {
		t.Fatal(err)
	}
	if len(bundleInfo.Parameters) != 1 {
		t.Fatalf("expected the parameter domain alone, got %+v", bundleInfo.Parameters)
	}
	if got := bundleInfo.Parameters[0].Name; got != "domain" {
		t.Errorf("expected the parameter domain, got %s", got)
	}
	if len(bundleInfo.Credentials) != 0 {
		t.Errorf("expected no credential, got %+v", bundleInfo.Credentials)
	}
	if got := world.listActions(); len(got) > 0 {
		t.Errorf("expected no installer run, got %v", got)
	}
}
