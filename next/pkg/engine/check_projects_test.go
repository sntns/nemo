package engine

import (
	"errors"
	"strings"
	"testing"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/installer"
	"github.com/sntns/nemo/next/pkg/installer/swarm"
	"github.com/sntns/nemo/next/pkg/records/memory"
)

const manifestWithWeb = `
schemaVersion: 1
name: shop
target:
  orchestrator: swarm
remote: docker://registry.example.com/shop/{{.Component}}:{{.Version}}
installations:
  - name: database
    bundle:
      version: 16.2.0
  - name: web
    bundle:
      version: 1.0.0
`

// newWorldWithWeb returns a world with a bundle that nemo built from this compose
// document. The engine has the checks of gill.
func newWorldWithWeb(t *testing.T, composeJSON string) *fakeWorld {
	t.Helper()
	world := newFakeWorld(t)
	world.engine.plugins.ProjectValidators = installer.ProjectValidators{swarm.Name: swarm.Validate}
	databaseDocument := decodeBundleDocument(t, databaseBundleJSON)
	databaseDocument["parameters"] = map[string]any{
		"nemo-orchestrator": map[string]any{
			"definition":  "text",
			"destination": map[string]any{"env": "NEMO_ORCHESTRATOR"},
		},
	}
	world.bundles.pushBundle(t, "database", "16.2.0", databaseDocument)
	world.bundles.pushBundle(t, "web", "1.0.0", newWebDocument(t, composeJSON))
	world.driver.RegisterProgram("registry.example.com/shop/web:1.0.0-installer", succeedInstaller)
	return world
}

func newWebDocument(t *testing.T, composeJSON string) map[string]any {
	t.Helper()
	return decodeBundleDocument(t, `{
		"definitions": {
			"text": {"type": "string"},
			"secret": {"type": "string", "writeOnly": true}
		},
		"parameters": {
			"nemo-orchestrator": {"definition": "text", "destination": {"env": "NEMO_ORCHESTRATOR"}},
			"nemo-override": {"definition": "text", "destination": {"env": "NEMO_OVERRIDE"}},
			"replicas": {"definition": "text", "destination": {"env": "REPLICAS"}},
			"port": {"definition": "secret", "destination": {"env": "PORT"}},
			"database-url": {"definition": "text", "destination": {"env": "DATABASE_URL"}}
		},
		"credentials": {
			"token": {"env": "TOKEN"}
		},
		"custom": {
			"io.nemo.compose": {"schemaVersion": "1.0.0", "compose": [{"config": `+composeJSON+`}]},
			"io.cnab.dependencies": {"requires": {"db": {"bundle": "registry.example.com/shop/database"}}},
			"io.cnab.parameter-sources": {
				"database-url": {"priority": ["dependencies.output"], "sources": {"dependencies.output": {"dependency": "db", "name": "url"}}}
			}
		}
	}`)
}

// Nothing is installed if gill would refuse one installation of the stack.
func TestUpRefusesWhatGillRefuses(t *testing.T) {
	const webService = `{"services": {"web": {"image": "web:1", "deploy": {"replicas": "${REPLICAS:-1}"}, "ports": ["${PORT:-80}:80"]}}}`
	const givenURL = "      database-url: postgres://db\n"
	tests := []struct {
		name          string
		composeJSON   string
		inputsYAML    string
		expectedError string
	}{
		{
			name:        "what the orchestrator cannot do",
			composeJSON: `{"services": {"web": {"image": "web:1", "privileged": true, "pid": "host"}}}`,
			inputsYAML:  "    parameters:\n" + givenURL,
			expectedError: "web: services.web.pid: not supported by Swarm\n" +
				"web: services.web.privileged: not supported by Swarm",
		},
		{
			name:          "what the override of the manifest asks",
			composeJSON:   webService,
			inputsYAML:    "    override: 'services: {web: {privileged: true}}'\n    parameters:\n" + givenURL,
			expectedError: "web: services.web.privileged: not supported by Swarm",
		},
		{
			name:          "a parameter that compose refuses",
			composeJSON:   webService,
			inputsYAML:    "    parameters:\n      replicas: many\n" + givenURL,
			expectedError: "web: loading the compose project of web: error while interpolating services.web.deploy.replicas",
		},
		{
			name:          "a secret parameter that compose refuses",
			composeJSON:   webService,
			inputsYAML:    "    parameters:\n      port: hunter2\n" + givenURL,
			expectedError: "web: loading the compose project of web: invalid hostPort: ****",
		},
		{
			name:          "a secret without a value",
			composeJSON:   `{"services": {"web": {"image": "web:1", "secrets": ["token"]}}, "secrets": {"token": {"environment": "TOKEN"}}}`,
			inputsYAML:    "    parameters:\n" + givenURL,
			expectedError: "web: secrets.token: variable TOKEN has no value: it must be a parameter or a credential that is provided",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			world := newWorldWithWeb(t, tc.composeJSON)

			upError := world.getUpError(t, manifestWithWeb+tc.inputsYAML, UpOptions{})

			if !strings.Contains(upError, tc.expectedError) {
				t.Errorf("expected the error\n%s\ngot\n%s", tc.expectedError, upError)
			}
			if strings.Contains(upError, "hunter2") {
				t.Errorf("expected no secret in the error, got %s", upError)
			}
			_, planError := world.engine.PlanUp(t.Context(), Stack{Manifest: decodeManifest(t, manifestWithWeb+tc.inputsYAML)}, UpOptions{})
			if planError == nil || planError.Error() != upError {
				t.Errorf("expected the same error for the plan, got %v", planError)
			}
		})
	}
}

// Its secret has no value either, but only the credential is reported.
func TestUpWithoutCredentialIsNotChecked(t *testing.T) {
	const composeJSON = `{"services": {"web": {"image": "web:1", "secrets": ["token"]}}, "secrets": {"token": {"environment": "TOKEN"}}}`
	world := newWorldWithWeb(t, composeJSON)
	document := newWebDocument(t, composeJSON)
	document["credentials"].(map[string]any)["token"].(map[string]any)["required"] = true
	world.bundles.pushBundle(t, "web", "1.0.0", document)

	stack := Stack{
		Manifest: decodeManifest(t, manifestWithWeb+"    parameters:\n      database-url: postgres://db\n"),
		Records:  memory.New(nil),
	}
	_, err := world.engine.PlanUp(t.Context(), stack, UpOptions{})

	const expectedError = "web: credential token is required but was not provided"
	if err == nil || err.Error() != expectedError {
		t.Errorf("expected only the error %q, got %v", expectedError, err)
	}
}

// The output of a database that is not installed yet is not known: gill makes its checks
// itself, after the database is installed.
func TestUpWithUnknownParameterIsNotChecked(t *testing.T) {
	world := newWorldWithWeb(t, `{"services": {"web": {"image": "web:1", "privileged": true}}}`)
	stack := Stack{
		Manifest: decodeManifest(t, manifestWithWeb),
		Records:  memory.New(nil),
	}

	if _, err := world.engine.Up(t.Context(), stack, UpOptions{}); err != nil {
		t.Fatal(err)
	}

	checkActions(t, world.listActions(), "install database", "install web")
}

// The gill of the bundle accepted it, and nothing of it changes: a newer nemo with other
// checks does not refuse the stack.
func TestUpChecksOnlyWhatItChanges(t *testing.T) {
	world := newWorldWithWeb(t, `{"services": {"web": {"image": "web:1", "privileged": true}}}`)
	manifestYAML := manifestWithWeb + "    parameters:\n      database-url: postgres://db\n"
	recordsStore := memory.New(nil)
	validators := world.engine.plugins.ProjectValidators
	world.engine.plugins.ProjectValidators = nil
	stack := Stack{
		Manifest: decodeManifest(t, manifestYAML),
		Records:  recordsStore,
	}
	if _, err := world.engine.Up(t.Context(), stack, UpOptions{}); err != nil {
		t.Fatal(err)
	}
	world.engine.plugins.ProjectValidators = validators

	if _, err := world.engine.Up(t.Context(), stack, UpOptions{}); err != nil {
		t.Errorf("expected nothing to refuse, got %v", err)
	}
	stack.Manifest = decodeManifest(t, manifestYAML+"      replicas: \"2\"\n")
	_, err := world.engine.Up(t.Context(), stack, UpOptions{})
	if !errors.Is(err, errdefs.ErrInvalid) {
		t.Errorf("expected the upgrade to be refused, got %v", err)
	}
	checkActions(t, world.listActions(), "install database", "install web", "upgrade database", "upgrade web")
}

// What is only in the image of the installer is not known here: nothing is refused for it.
func TestUpWithFileOfTheInstallerImage(t *testing.T) {
	world := newWorldWithWeb(t, `{
		"services": {"web": {"image": "web:1", "configs": ["site"], "secrets": ["key"]}},
		"configs": {"site": {"file": "/cnab/app/site.conf"}},
		"secrets": {"key": {"file": "/cnab/app/key.pem"}}
	}`)
	stack := Stack{
		Manifest: decodeManifest(t, manifestWithWeb+"    parameters:\n      database-url: postgres://db\n"),
		Records:  memory.New(nil),
	}

	if _, err := world.engine.Up(t.Context(), stack, UpOptions{}); err != nil {
		t.Fatal(err)
	}

	checkActions(t, world.listActions(), "install database", "install web")
}

// The new version of web needs what the new version of database gives.
func TestUpWithOutputThatChanges(t *testing.T) {
	// Given a database whose output is no port
	world := newWorldWithWeb(t, `{"services": {"web": {"image": "web:1"}}}`)
	recordsStore := memory.New(nil)
	stack := Stack{
		Manifest: decodeManifest(t, manifestWithWeb),
		Records:  recordsStore,
	}
	if _, err := world.engine.Up(t.Context(), stack, UpOptions{}); err != nil {
		t.Fatal(err)
	}

	// When another version of the database is installed, and web publishes its output
	databaseDocument := decodeBundleDocument(t, databaseBundleJSON)
	databaseDocument["parameters"] = map[string]any{
		"nemo-orchestrator": map[string]any{
			"definition":  "text",
			"destination": map[string]any{"env": "NEMO_ORCHESTRATOR"},
		},
	}
	world.bundles.pushBundle(t, "database", "17.0.0", databaseDocument)
	world.driver.RegisterProgram("registry.example.com/shop/database:17.0.0-installer", succeedInstaller)
	manifestYAML := strings.Replace(manifestWithWeb, "16.2.0", "17.0.0", 1) +
		"    override: 'services: {web: {ports: [\"${DATABASE_URL}:80\"]}}'\n"
	stack.Manifest = decodeManifest(t, manifestYAML)
	_, err := world.engine.PlanUp(t.Context(), stack, UpOptions{})

	// Then the output of the last run refuses nothing
	if err != nil {
		t.Errorf("expected no error, got %v", err)
	}
}

// The checks are given what gill would be: each case would have another end if one of its
// inputs were lost.
func TestUpChecksWithTheInputsOfGill(t *testing.T) {
	longServiceName := strings.Repeat("a", 59)
	tests := []struct {
		name          string
		composeJSON   string
		changeBundle  func(document map[string]any)
		copiedImages  map[string]string
		inputsYAML    string
		expectedError string
	}{
		{
			name:        "a parameter that is given in a file",
			composeJSON: `{"services": {"web": {"image": "web:1"}}}`,
			changeBundle: func(document map[string]any) {
				document["parameters"].(map[string]any)["size"] = map[string]any{
					"definition":  "text",
					"required":    true,
					"destination": map[string]any{"path": "/cnab/app/size"},
				}
			},
			inputsYAML: "      size: \"2\"\n",
		},
		{
			name:        "a network that nemo creates with what gill does not know",
			composeJSON: `{"services": {"web": {"image": "web:1", "networks": ["back"]}}, "networks": {"back": {"enable_ipv6": true}}}`,
		},
		{
			name:          "a name that is too long with the one of the stack",
			composeJSON:   `{"services": {"` + longServiceName + `": {"image": "web:1"}}}`,
			expectedError: "the service name shop_" + longServiceName + " has 64 characters",
		},
		{
			name:         "an image that was not copied with the bundle",
			composeJSON:  `{"services": {"web": {"image": "web:1"}, "other": {"image": "other:1"}}}`,
			copiedImages: map[string]string{"web:1": "registry.example.com/shop/web@sha256:" + strings.Repeat("e", 64)},
			changeBundle: func(document map[string]any) {
				document["images"] = map[string]any{
					"web": map[string]any{
						"imageType":     "docker",
						"image":         "web:1",
						"contentDigest": "sha256:" + strings.Repeat("e", 64),
					},
				}
			},
			expectedError: "web: services.other.image: image other:1 was not copied with the bundle",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			world := newWorldWithWeb(t, tc.composeJSON)
			if tc.changeBundle != nil {
				document := newWebDocument(t, tc.composeJSON)
				tc.changeBundle(document)
				world.bundles.pushBundle(t, "web", "1.0.0", document)
			}
			const webAddress = "docker://registry.example.com/shop/web:1.0.0"
			webBundle := world.bundles.bundles[webAddress]
			webBundle.Images = tc.copiedImages
			world.bundles.bundles[webAddress] = webBundle
			stack := Stack{
				Manifest: decodeManifest(t, manifestWithWeb+"    parameters:\n      database-url: postgres://db\n"+tc.inputsYAML),
				Records:  memory.New(nil),
			}

			_, err := world.engine.PlanUp(t.Context(), stack, UpOptions{})

			if tc.expectedError == "" && err != nil {
				t.Errorf("expected no error, got %v", err)
			}
			if tc.expectedError != "" && (err == nil || !strings.Contains(err.Error(), tc.expectedError)) {
				t.Errorf("expected the error %q, got %v", tc.expectedError, err)
			}
		})
	}
}

// A parameter that only an install takes is not asked of an upgrade.
func TestUpChecksTheActionThatRuns(t *testing.T) {
	const composeJSON = `{"services": {"web": {"image": "web:1", "deploy": {"replicas": "${SIZE:-1}"}}}}`
	world := newWorldWithWeb(t, composeJSON)
	document := newWebDocument(t, composeJSON)
	document["parameters"].(map[string]any)["size"] = map[string]any{
		"definition":  "text",
		"required":    true,
		"applyTo":     []string{"install"},
		"destination": map[string]any{"env": "SIZE"},
	}
	world.bundles.pushBundle(t, "web", "1.0.0", document)
	manifestYAML := manifestWithWeb + "    parameters:\n      database-url: postgres://db\n"
	stack := Stack{Records: memory.New(nil)}

	stack.Manifest = decodeManifest(t, manifestYAML+"      size: many\n")
	_, err := world.engine.Up(t.Context(), stack, UpOptions{})
	if err == nil || !strings.Contains(err.Error(), "services.web.deploy.replicas") {
		t.Errorf("expected the size of the install to be refused, got %v", err)
	}

	stack.Manifest = decodeManifest(t, manifestYAML+"      size: \"2\"\n")
	if _, err := world.engine.Up(t.Context(), stack, UpOptions{}); err != nil {
		t.Fatal(err)
	}
	stack.Manifest = decodeManifest(t, manifestYAML+"      size: \"2\"\n      replicas: \"3\"\n")
	if _, err := world.engine.Up(t.Context(), stack, UpOptions{}); err != nil {
		t.Errorf("expected the upgrade to be accepted, got %v", err)
	}
}

// Another tool built the bundle: what its installer accepts is not known.
func TestUpDoesNotCheckAnotherTool(t *testing.T) {
	world := newWorldWithWeb(t, `{"services": {"web": {"image": "web:1", "privileged": true}}}`)
	pushForeignBundle(t, world, "web", "1.0.0", newWebDocument(t, `{"services": {"web": {"image": "web:1", "privileged": true}}}`))
	stack := Stack{
		Manifest: decodeManifest(t, manifestWithWeb+"    parameters:\n      database-url: postgres://db\n"),
		Records:  memory.New(nil),
	}

	if _, err := world.engine.PlanUp(t.Context(), stack, UpOptions{}); err != nil {
		t.Errorf("expected no error, got %v", err)
	}
}
