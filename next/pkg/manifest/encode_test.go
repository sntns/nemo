package manifest_test

import (
	"encoding/json"
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"

	"github.com/sntns/nemo/next/pkg/manifest"
)

func TestEncode(t *testing.T) {
	t.Setenv("HOME", "/home/shop")
	const text = `
schemaVersion: 1
name: shop
target:
  orchestrator: kubernetes
  tls:
    ca: {path: certs/ca.pem}
    cert: {path: /etc/certs/cert.pem}
    key: {env: TLS_KEY}
  kubernetes:
    kubeconfig: {path: kube/config}
remote: oci:bundles/{{.Component}}.oci
records: ./records
installer:
  driver: kubernetes
  deadline: 30m
  kubernetes:
    kubeconfig: {path: $HOME/config}
parameters:
  level: 5
  certificate: {path: certs/level.pem}
credentials:
  - {name: vendor-token, source: {path: vendor-token}}
installations:
  - name: api
    bundle: {file: api/bundle.json}
    parameters:
      key: {path: api-key}
    credentials:
      - {name: token, source: {path: ../token}}
  - name: legacy
    external:
      outputs:
        certificate: {path: certs/legacy.pem}
`
	const expected = `credentials:
    - name: vendor-token
      source:
        path: /stacks/shop/vendor-token
installations:
    - bundle:
        file: /stacks/shop/api/bundle.json
      credentials:
        - name: token
          source:
            path: /stacks/token
      name: api
      parameters:
        key:
            path: /stacks/shop/api-key
    - external:
        outputs:
            certificate:
                path: /stacks/shop/certs/legacy.pem
      name: legacy
installer:
    deadline: 30m0s
    driver: kubernetes
    kubernetes:
        kubeconfig:
            path: $HOME/config
name: shop
parameters:
    certificate:
        path: /stacks/shop/certs/level.pem
    level: "5"
records: /stacks/shop/records
remote: oci:/stacks/shop/bundles/{{.Component}}.oci
schemaVersion: 1
target:
    kubernetes:
        kubeconfig:
            path: /stacks/shop/kube/config
    orchestrator: kubernetes
    tls:
        ca:
            path: /stacks/shop/certs/ca.pem
        cert:
            path: /etc/certs/cert.pem
        key:
            env: TLS_KEY
`
	stackManifest, err := decodeAndValidate(text)
	if err != nil {
		t.Fatal(err)
	}

	data, err := stackManifest.Encode()

	if err != nil {
		t.Fatal(err)
	}
	if document := formatUnixPaths(t, string(data)); document != expected {
		t.Errorf("expected\n%s\ngot\n%s", expected, document)
	}

	t.Run("reads the same from another folder", func(t *testing.T) {
		movedManifest, err := manifest.Decode(data, "/elsewhere")
		if err != nil {
			t.Fatal(err)
		}
		movedData, err := movedManifest.Encode()
		if err != nil {
			t.Fatal(err)
		}
		if document := formatUnixPaths(t, string(movedData)); document != expected {
			t.Errorf("expected\n%s\ngot\n%s", expected, document)
		}
	})
}

func TestEncodeWithoutSecrets(t *testing.T) {
	newSecret := func() *manifest.Source {
		return &manifest.Source{Key: "value", Value: "hunter2"}
	}
	stackManifest := manifest.Manifest{
		Name: "shop",
		Target: manifest.Target{
			Orchestrator: "kubernetes",
			TLS: &manifest.TLS{
				CA:   newSecret(),
				Cert: &manifest.Source{Key: "path", Value: "certs/cert.pem"},
				Key:  newSecret(),
			},
			Settings: map[string]json.RawMessage{
				"kubernetes": json.RawMessage(`{"context":"staging","kubeconfig":{"value":"hunter2"}}`),
			},
		},
		Installer: manifest.Installer{
			Driver: "kubernetes",
			Settings: map[string]json.RawMessage{
				"kubernetes": json.RawMessage(`{"kubeconfig":{"value":"hunter2"}}`),
			},
		},
		Parameters: map[string]manifest.Value{
			"level": manifest.NewLiteralValue("debug"),
			"key":   {Source: newSecret()},
		},
		Credentials: []manifest.Credential{
			{Name: "vendor-token", Source: *newSecret()},
			{Name: "registry-token", Source: manifest.Source{Key: "env", Value: "REGISTRY_TOKEN"}},
		},
		Installations: []manifest.Installation{
			{
				Name:        "api",
				Bundle:      manifest.BundleRef{File: "api/bundle.json"},
				Parameters:  map[string]manifest.Value{"key": {Source: newSecret()}},
				Credentials: []manifest.Credential{{Name: "token", Source: *newSecret()}},
			},
			{
				Name:     "legacy",
				External: &manifest.External{Outputs: map[string]manifest.Source{"url": *newSecret()}},
			},
		},
	}
	const expected = `credentials:
    - name: vendor-token
      source:
        env: SHOP_CREDENTIALS_VENDOR_TOKEN
    - name: registry-token
      source:
        env: REGISTRY_TOKEN
installations:
    - bundle:
        file: api/bundle.json
      credentials:
        - name: token
          source:
            env: SHOP_API_CREDENTIALS_TOKEN
      name: api
      parameters:
        key:
            env: SHOP_API_PARAMETERS_KEY
    - external:
        outputs:
            url:
                env: SHOP_LEGACY_EXTERNAL_OUTPUTS_URL
      name: legacy
installer:
    driver: kubernetes
    kubernetes:
        kubeconfig:
            env: SHOP_INSTALLER_KUBERNETES_KUBECONFIG
name: shop
parameters:
    key:
        env: SHOP_PARAMETERS_KEY
    level: debug
schemaVersion: 1
target:
    kubernetes:
        context: staging
        kubeconfig:
            env: SHOP_TARGET_KUBERNETES_KUBECONFIG
    orchestrator: kubernetes
    tls:
        ca:
            env: SHOP_TARGET_TLS_CA
        cert:
            path: certs/cert.pem
        key:
            env: SHOP_TARGET_TLS_KEY
`

	data, err := stackManifest.EncodeWithoutSecrets()

	if err != nil {
		t.Fatal(err)
	}
	if string(data) != expected {
		t.Errorf("expected\n%s\ngot\n%s", expected, data)
	}
	if stackManifest.Credentials[0].Source != *newSecret() || *stackManifest.Target.TLS.CA != *newSecret() {
		t.Error("expected the manifest itself to keep its values")
	}
}

// cnab-go reads the kind of a source in any case, and a plugin may have a source
// at any depth of its settings.
func TestEncodeWithoutSecretsHidesEverySecret(t *testing.T) {
	const secret = "hunter2"
	stackManifest := manifest.Manifest{
		Name: "shop",
		Target: manifest.Target{
			Orchestrator: "kubernetes",
			Settings: map[string]json.RawMessage{
				"kubernetes": json.RawMessage(`{"kubeconfig":{"Value":"hunter2"},"proxy":{"token":{"value":"hunter2"}},"users":[{"password":{"value":"hunter2"}}]}`),
			},
		},
		Credentials: []manifest.Credential{
			{Name: "vendor-token", Source: manifest.Source{Key: "Value", Value: secret}},
		},
	}

	data, err := stackManifest.EncodeWithoutSecrets()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), secret) {
		t.Errorf("expected no secret, got\n%s", data)
	}
	for _, variable := range []string{"SHOP_TARGET_KUBERNETES_KUBECONFIG", "SHOP_TARGET_KUBERNETES_PROXY_TOKEN", "SHOP_TARGET_KUBERNETES_USERS_0_PASSWORD", "SHOP_CREDENTIALS_VENDOR_TOKEN"} {
		if !strings.Contains(string(data), "env: "+variable+"\n") {
			t.Errorf("expected the variable %s, got\n%s", variable, data)
		}
	}
}

// A parameter of Sensitive is a secret, even if it is written as a text.
func TestEncodeWithoutSecretsHidesSensitiveParameters(t *testing.T) {
	stackManifest := manifest.Manifest{
		Name: "shop",
		Parameters: map[string]manifest.Value{
			"shared-key": manifest.NewLiteralValue("hunter2"),
			"level":      manifest.NewLiteralValue("debug"),
		},
		Installations: []manifest.Installation{
			{
				Name: "api",
				Parameters: map[string]manifest.Value{
					"key":    manifest.NewLiteralValue("hunter2"),
					"region": manifest.NewLiteralValue("eu"),
					"token":  manifest.NewSourceValue("env", "TOKEN"),
				},
				Sensitive: []string{"key", "shared-key", "token"},
			},
			{
				Name:       "web",
				Parameters: map[string]manifest.Value{"key": manifest.NewLiteralValue("home")},
			},
		},
	}
	const expected = `installations:
    - name: api
      parameters:
        key:
            env: SHOP_API_PARAMETERS_KEY
        region: eu
        token:
            env: TOKEN
      sensitive:
        - key
        - shared-key
        - token
    - name: web
      parameters:
        key: home
name: shop
parameters:
    level: debug
    shared-key:
        env: SHOP_PARAMETERS_SHARED_KEY
schemaVersion: 1
target: {}
`

	data, err := stackManifest.EncodeWithoutSecrets()

	if err != nil {
		t.Fatal(err)
	}
	if string(data) != expected {
		t.Errorf("expected\n%s\ngot\n%s", expected, data)
	}
}

// Two places may have different secrets, so they never have the same variable.
func TestEncodeWithoutSecretsNamesEachVariableOnce(t *testing.T) {
	secret := manifest.Source{Key: "value", Value: "hunter2"}
	stackManifest := manifest.Manifest{
		Name: "shop",
		Credentials: []manifest.Credential{
			{Name: "api-token", Source: secret},
			{Name: "api_token", Source: secret},
			{Name: "api.token", Source: secret},
			{Name: "vendor", Source: secret},
			{Name: "other", Source: manifest.Source{Key: "env", Value: "SHOP_CREDENTIALS_VENDOR"}},
		},
	}

	data, err := stackManifest.EncodeWithoutSecrets()
	if err != nil {
		t.Fatal(err)
	}
	sharedManifest, err := manifest.Decode(data, "/stacks/shop")
	if err != nil {
		t.Fatal(err)
	}

	expectedVariables := []string{
		"SHOP_CREDENTIALS_API_TOKEN",
		"SHOP_CREDENTIALS_API_TOKEN_2",
		"SHOP_CREDENTIALS_API_TOKEN_3",
		"SHOP_CREDENTIALS_VENDOR_2",
		"SHOP_CREDENTIALS_VENDOR",
	}
	for index, expectedVariable := range expectedVariables {
		credential := sharedManifest.Credentials[index]
		expectedSource := manifest.Source{Key: "env", Value: expectedVariable}
		if credential.Source != expectedSource {
			t.Errorf("expected credential %s from %s, got %+v", credential.Name, expectedVariable, credential.Source)
		}
	}
}

// Only {value: TEXT} alone is a source: a toleration of Kubernetes also has a key
// named value.
func TestEncodeWithoutSecretsKeepsOtherSettings(t *testing.T) {
	const settings = `{"replicas":1.10,"tolerations":[{"effect":"NoSchedule","key":"dedicated","operator":"Equal","value":"nemo"}],"weight":{"value":5}}`
	stackManifest := manifest.Manifest{
		Name: "shop",
		Installer: manifest.Installer{
			Driver:   "kubernetes",
			Settings: map[string]json.RawMessage{"kubernetes": json.RawMessage(settings)},
		},
	}

	data, err := stackManifest.EncodeWithoutSecrets()
	if err != nil {
		t.Fatal(err)
	}
	sharedManifest, err := manifest.Decode(data, "/stacks/shop")
	if err != nil {
		t.Fatal(err)
	}

	if string(sharedManifest.Installer.Settings["kubernetes"]) != settings {
		t.Errorf("expected settings %s, got %s", settings, sharedManifest.Installer.Settings["kubernetes"])
	}
}

// yaml.Marshal writes some texts of several lines that it reads back differently.
func TestEncodeThenDecodeGivesTheSameManifest(t *testing.T) {
	parts := []string{
		" ", "  ", "\t", "\n", "\n\n", "\r", "# comment", "key", ": ", "- ", "---", "...",
		"\"", "'", "\\", "|", ">", "{", "}", "&a", "*a", "%", "~", "é", "\u2028", "\x01",
		"0755", "1.10", "true", "2026-01-01",
	}
	texts := []string{
		"\nservices:\n  api: {}\n",
		"  # The API\nservices:\n  api: {}\n",
		"\n  key\n",
		"\t\n",
		"services:\n  api: {}\n\n",
	}
	random := rand.New(rand.NewPCG(1, 2))
	for range 5000 {
		text := ""
		for range random.IntN(7) {
			text += parts[random.IntN(len(parts))]
		}
		texts = append(texts, text)
	}

	for _, text := range texts {
		settings, err := json.Marshal(map[string]any{
			"list": []any{
				text,
				map[string]any{"key": text},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		stackManifest := &manifest.Manifest{
			SchemaVersion: manifest.SchemaVersion,
			Name:          "shop",
			Target: manifest.Target{
				Orchestrator: "kubernetes",
				Settings:     map[string]json.RawMessage{"kubernetes": settings},
			},
			Installations: []manifest.Installation{
				{
					Name:       "api",
					Parameters: map[string]manifest.Value{"level": manifest.NewLiteralValue(text)},
					Override:   text,
				},
			},
		}

		data, err := stackManifest.Encode()
		if err != nil {
			t.Fatal(err)
		}
		decodedManifest, err := manifest.Decode(data, "")

		if err != nil {
			t.Errorf("%q: %v", text, err)
			continue
		}
		if !reflect.DeepEqual(decodedManifest, stackManifest) {
			t.Errorf("expected %+v, got %+v", stackManifest, decodedManifest)
		}
	}
}
