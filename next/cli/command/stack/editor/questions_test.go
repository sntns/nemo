package editor

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cnabio/cnab-go/bundle/definition"

	"github.com/sntns/nemo/next/pkg/engine"
	"github.com/sntns/nemo/next/pkg/manifest"
)

// newShopEngine has the bundles database and api, in a registry. api takes one of its
// parameters from an output of database.
func newShopEngine() *fakeEngine {
	isSecret := true
	database := &engine.BundleInfo{
		Version: "1.4.0",
		Parameters: []engine.BundleValue{
			{Name: "nemo-timeout", Schema: &definition.Schema{Type: "string", Default: "5m"}},
			{Name: "region", Description: "Where the data is kept", Required: true, Schema: &definition.Schema{Type: "string"}},
			{Name: "size", Schema: &definition.Schema{Type: "integer", Default: 10}},
		},
		Credentials: []engine.BundleValue{{Name: "db-password", Description: "The password of the database", Required: true}},
		VolumeTypes: map[string]string{"files": "data"},
	}
	api := &engine.BundleInfo{
		Version: "1.4.0",
		Parameters: []engine.BundleValue{
			{Name: "db-url", Required: true, Schema: &definition.Schema{Type: "string"}, DefaultOutput: &engine.BundleOutputRef{Dependency: "db", Output: "url"}},
			{Name: "log-level", Schema: &definition.Schema{Type: "string", Default: "info", Enum: []any{"debug", "info"}}},
			{Name: "region", Required: true, Schema: &definition.Schema{Type: "string"}},
			{Name: "salt", Sensitive: true, Schema: &definition.Schema{Type: "string", WriteOnly: &isSecret}},
			{Name: "purge-older-than", Required: true, ApplyTo: []string{"purge"}, Schema: &definition.Schema{Type: "string"}},
		},
	}
	return &fakeEngine{
		bundles: map[string]*engine.BundleInfo{
			"docker://registry.example.com/shop/database:1.4.0": database,
			"docker://registry.example.com/shop/api:1.4.0":      api,
		},
		tags: map[string][]string{
			"docker://registry.example.com/shop/database": {"1.3.0", "1.4.0", "1.10.0-rc.1", "latest", "sha256-aaaa.sig"},
		},
	}
}

func TestCreateFromRegistry(t *testing.T) {
	newManifest := &manifest.Manifest{SchemaVersion: manifest.SchemaVersion}
	session := openTestEditor(t, newShopEngine(), newManifest, ModeCreate)

	session.expectQuestion(questionName, "")
	session.answer("shop")
	session.expectQuestion(questionBundleSource, "")
	session.press("enter")
	session.expectQuestion(questionRegistry, "")
	session.answer("registry.example.com/shop/")
	session.expectQuestion(questionBundleNames, "")
	session.answer("database api")
	session.expectQuestion(questionVersion, "")
	session.expectText("1.10.0-rc.1\n > 1.4.0")
	session.press("enter")
	session.expectQuestion(questionOrchestrator, "")
	session.press("down", "down", "enter")
	session.expectQuestion(questionDocker, "")
	session.press("down", "enter")
	session.expectQuestion(questionHost, "")
	session.answer("ssh://deploy@vm1")
	session.expectQuestion(questionImages, "")
	session.press("enter")
	session.expectQuestion(questionVolumeType, "data")
	session.press("right", "enter")
	session.answer("/srv/volumes")
	session.expectQuestion(questionParameter, "db-url")
	session.expectText("By default: output url of db.")
	session.press("enter")
	session.expectQuestion(questionParameter, "log-level")
	session.press("enter")
	session.expectQuestion(questionParameter, "purge-older-than")
	session.press("enter")
	session.expectQuestion(questionParameter, "region")
	session.expectText("Where the data is kept. For database, api. Required.", "Parameters 4/6")
	session.answer("eu6")
	session.expectQuestion(questionParameter, "salt")
	session.press("enter")
	session.expectQuestion(questionParameter, "size")
	session.answer("20")
	session.expectQuestion(questionCredential, "db-password")
	session.press("right", "enter")
	session.answer("DB_PASSWORD")
	session.expectQuestion(questionReview, "")
	session.expectText("Create stack shop", "info (default)")
	if strings.Contains(session.text(), "!") {
		t.Errorf("expected nothing to answer, got:\n%s", session.text())
	}
	session.press("enter")

	session.expectSaved()
	expectManifest(t, newManifest, `schemaVersion: 1
name: shop
remote: docker://registry.example.com/shop/{{.Component}}:{{.Version}}
target:
  orchestrator: swarm
  host: ssh://deploy@vm1
  volumes:
    data:
      driver: local
      options:
        type: none
        o: bind
        device: /srv/volumes/{{.Stack}}/{{.Name}}
      provision:
        directory: "{{.Stack}}/{{.Name}}"
        volume:
          driver: local
          options:
            type: none
            o: bind
            device: /srv/volumes
parameters:
  region: eu6
  size: "20"
credentials:
  - name: db-password
    source:
      env: DB_PASSWORD
installations:
  - name: database
    bundle:
      version: 1.4.0
  - name: api
    bundle:
      version: 1.4.0
`)
}

func TestCreateFromFolder(t *testing.T) {
	folder := t.TempDir()
	nemoEngine := &fakeEngine{bundles: map[string]*engine.BundleInfo{
		formatLayoutAddress(folder, "api"):      {Version: "1.4.0"},
		formatLayoutAddress(folder, "database"): {Version: "16.2.0"},
	}}
	// gill.oci is the image of an installer, and not a bundle.
	for _, folderName := range []string{"api.oci", "database.oci", "gill.oci", "notes"} {
		if err := os.Mkdir(filepath.Join(folder, folderName), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	newManifest := &manifest.Manifest{SchemaVersion: manifest.SchemaVersion, Name: "shop"}
	session := openTestEditor(t, nemoEngine, newManifest, ModeCreate)

	session.expectQuestion(questionBundleSource, "")
	session.press("down", "enter")
	session.expectQuestion(questionFolder, "")
	session.answer(folder)
	session.expectQuestion(questionLayouts, "")
	session.expectText("[ ] api 1.4.0", "[ ] database 16.2.0")
	if strings.Contains(session.text(), "gill") {
		t.Errorf("expected no layout that is not a bundle, got:\n%s", session.text())
	}
	session.press("enter")
	session.expectText("choose at least one bundle, with the space bar")
	session.press("space", "down", "space", "enter")
	session.expectQuestion(questionOrchestrator, "")
	session.press("enter", "enter")
	session.expectQuestion(questionImages, "")
	session.expectText(" > nemo loads them")
	session.press("enter")
	session.expectQuestion(questionReview, "")
	session.press("enter")

	session.expectSaved()
	expectManifest(t, newManifest, `schemaVersion: 1
name: shop
remote: oci:`+folder+`/{{.Component}}.oci
target:
  orchestrator: compose
  images: load
installations:
  - name: api
    bundle:
      version: 1.4.0
  - name: database
    bundle:
      version: 16.2.0
`)
}

func TestRefusedAnswers(t *testing.T) {
	tests := []struct {
		kind     questionKind
		name     string
		text     string
		expected string
	}{
		{kind: questionName, text: "", expected: "the name of the stack is required"},
		{kind: questionName, text: "My Shop", expected: "invalid stack name My Shop"},
		{kind: questionName, text: "taken", expected: "stack taken already exists"},
		{kind: questionRegistry, text: "", expected: "the registry is required"},
		{kind: questionRegistry, text: "https://registry.example.com", expected: "expected a registry and a folder"},
		{kind: questionRegistry, text: "registry.example.com/shop:1.4.0", expected: "expected a registry and a folder"},
		{kind: questionRegistry, text: "registry.example.com/{{.Component}}", expected: "expected a registry and a folder"},
		{kind: questionFolder, text: "", expected: "the folder is required"},
		{kind: questionRemote, text: "", expected: "the address is required"},
		{kind: questionRemote, text: "registry.example.com/{{.Component}}:{{.Version}}", expected: "expected docker:// or oci: at the start of the address"},
		{kind: questionRemote, text: "docker://registry.example.com/{{.Componnt}}", expected: "remote: "},
		{kind: questionRemote, text: "docker://Registry Example/{{.Component}}", expected: "the address of the bundle api 1.4.0 would be"},
		{kind: questionFolder, text: "/media/{{.Component}}", expected: "expected the path of a folder"},
		{kind: questionBundleNames, text: "", expected: "give at least one bundle"},
		{kind: questionBundleNames, text: "api Web", expected: `invalid installation name "Web"`},
		{kind: questionBundleNames, text: "api api", expected: "api is given twice"},
		{kind: questionVersion, text: "", expected: "the version is required"},
		{kind: questionHost, text: "", expected: "the address is required"},
		{kind: questionHost, text: "https://vm1", expected: "expected an address that starts with"},
		{kind: questionContext, text: "", expected: "the name of the context is required"},
		{kind: questionVolumeType, name: "folder", text: "srv", expected: "expected the absolute path of a folder"},
		{kind: questionVolumeType, name: "folder", text: "/", expected: "expected the absolute path of a folder"},
		{kind: questionVolumeType, name: "nfs", text: "nas,ro:/exports", expected: "expected SERVER:/PATH"},
		{kind: questionVolumeType, name: "nfs", text: "10.0.0.20", expected: "expected SERVER:/PATH"},
		{kind: questionParameter, name: "size", text: "ten", expected: "expected a value of type integer"},
		{kind: questionParameter, name: "log-level", text: "trace", expected: "expected one of: debug, info"},
	}
	for _, tc := range tests {
		t.Run(string(tc.kind)+" "+tc.text, func(t *testing.T) {
			stackManifest := &manifest.Manifest{SchemaVersion: manifest.SchemaVersion}
			session := openTestEditor(t, newShopEngine(), stackManifest, ModeCreate)
			if tc.kind == questionParameter {
				stackManifest.Remote = "docker://registry.example.com/shop/{{.Component}}:{{.Version}}"
				session.model.draft.setRemoteInstallations([]string{"database", "api"})
				session.model.draft.setVersion("database", "1.4.0")
				session.model.draft.setVersion("api", "1.4.0")
				session.run(session.model.draft.startReading(question{kind: questionReview}))
			}
			manifestBefore := encodeManifest(t, stackManifest)
			askedQuestion := question{kind: tc.kind, name: tc.name}
			session.model.openQuestion(askedQuestion)
			if tc.kind == questionVolumeType {
				for session.model.screen.(*volumeTypeScreen).kind().key != tc.name {
					session.press("right")
				}
				session.press("enter")
			}

			session.answer(tc.text)

			session.expectText("! " + tc.expected)
			session.expectQuestion(tc.kind, tc.name)
			if manifestAfter := encodeManifest(t, stackManifest); manifestAfter != manifestBefore {
				t.Errorf("expected the manifest unchanged, got:\n%s", manifestAfter)
			}
		})
	}
}

const shopYAML = `schemaVersion: 1
name: shop
remote: docker://registry.example.com/shop/{{ .Component }}:{{ .Version }}
target:
  orchestrator: swarm
  volumes:
    data: {}
parameters:
  region: eu6
credentials:
  - name: db-password
    source:
      value: s3cr3t
installations:
  - name: database
    bundle:
      version: 1.4.0
      digest: sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa
  - name: api
    bundle:
      version: 1.4.0
`

func TestEditOneAnswer(t *testing.T) {
	tests := []struct {
		name string
		kind questionKind
		of   string
		// change types the new answer, up to the review.
		change   func(session *session)
		replaces []string
	}{
		{
			name:   "the version of one bundle, whose digest is no longer the right one",
			kind:   questionVersion,
			of:     "database",
			change: func(session *session) { session.press("down", "enter") },
			replaces: []string{
				"      version: 1.4.0\n      digest: sha256:" + strings.Repeat("a", 64) + "\n", "      version: 1.3.0\n",
			},
		},
		{
			name:     "a parameter",
			kind:     questionParameter,
			of:       "region",
			change:   func(session *session) { session.answer("eu7") },
			replaces: []string{"region: eu6", "region: eu7"},
		},
		{
			name:     "a parameter with a default",
			kind:     questionParameter,
			of:       "log-level",
			change:   func(session *session) { session.answer("debug") },
			replaces: []string{"  region: eu6", "  log-level: debug\n  region: eu6"},
		},
		{
			name:     "a parameter from a variable",
			kind:     questionParameter,
			of:       "region",
			change:   func(session *session) { session.press("up", "right", "right", "enter"); session.answer("REGION") },
			replaces: []string{"region: eu6", "region:\n    env: REGION"},
		},
		{
			name:     "a parameter to remove",
			kind:     questionParameter,
			of:       "region",
			change:   func(session *session) { session.answer("") },
			replaces: []string{"parameters:\n  region: eu6\n", ""},
		},
		{
			name: "a credential",
			kind: questionCredential,
			of:   "db-password",
			change: func(session *session) {
				session.press("up", "right", "right", "enter")
				session.answer("/run/db-password")
			},
			replaces: []string{"value: s3cr3t", "path: /run/db-password"},
		},
		{
			name:     "a password with spaces",
			kind:     questionCredential,
			of:       "db-password",
			change:   func(session *session) { session.answer(" two words ") },
			replaces: []string{"value: s3cr3t", `value: " two words "`},
		},
		{
			name:     "a credential to remove, with none",
			kind:     questionCredential,
			of:       "db-password",
			change:   func(session *session) { session.press("up", "right", "enter") },
			replaces: []string{"credentials:\n  - name: db-password\n    source:\n      value: s3cr3t\n", ""},
		},
		{
			name:     "a parameter to remove, with none",
			kind:     questionParameter,
			of:       "region",
			change:   func(session *session) { session.press("up", "left", "enter") },
			replaces: []string{"parameters:\n  region: eu6\n", ""},
		},
		{
			name: "a remote that the person writes",
			kind: questionBundleSource,
			change: func(session *session) {
				session.press("down", "down", "enter")
				session.answer("docker://registry.example.com/shop/{{ .Component }}/bundle:v{{ .Version }}")
				session.expectQuestion(questionBundleNames, "")
				session.press("ctrl+r")
			},
			replaces: []string{"shop/{{ .Component }}:{{ .Version }}", "shop/{{ .Component }}/bundle:v{{ .Version }}"},
		},
		{
			name:     "a credential to remove",
			kind:     questionCredential,
			of:       "db-password",
			change:   func(session *session) { session.answer("") },
			replaces: []string{"credentials:\n  - name: db-password\n    source:\n      value: s3cr3t\n", ""},
		},
		{
			name:     "a credential in a file, from the folder of the person",
			kind:     questionCredential,
			of:       "db-password",
			change:   func(session *session) { session.press("up", "right", "right", "enter"); session.answer("db-password") },
			replaces: []string{"value: s3cr3t", "path: " + filepath.Join(getWorkingDirectory(), "db-password")},
		},
		{
			name: "a credential in a file whose path starts with a variable",
			kind: questionCredential,
			of:   "db-password",
			change: func(session *session) {
				session.press("up", "right", "right", "enter")
				session.answer("$HOME/db-password")
			},
			replaces: []string{"value: s3cr3t", "path: $HOME/db-password"},
		},
		{
			name: "a Docker at an address",
			kind: questionDocker,
			change: func(session *session) {
				session.press("down", "enter")
				session.answer("ssh://deploy@vm1")
				session.press("ctrl+r")
			},
			replaces: []string{"  orchestrator: swarm\n", "  orchestrator: swarm\n  host: ssh://deploy@vm1\n"},
		},
		{
			name: "a volume type on NFS",
			kind: questionVolumeType,
			of:   "data",
			change: func(session *session) {
				session.press("right", "right", "enter")
				session.answer("10.0.0.20:/exports/")
			},
			replaces: []string{"    data: {}\n", `    data:
      driver: local
      options:
        type: nfs
        o: 'addr=10.0.0.20,rw,nfsvers=4{{AppendJoin .Options ","}}'
        device: ":/exports/{{.Stack}}/{{.Name}}"
      provision:
        directory: "{{.Stack}}/{{.Name}}"
        volume:
          driver: local
          options:
            type: nfs
            o: addr=10.0.0.20,rw,nfsvers=4
            device: ":/exports/"
`},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			stackManifest := decodeManifest(t, shopYAML)
			session := openTestEditor(t, newShopEngine(), stackManifest, ModeEdit)

			session.openLine(tc.kind, tc.of)
			tc.change(session)
			session.save()

			session.expectSaved()
			expectManifest(t, stackManifest, strings.NewReplacer(tc.replaces...).Replace(shopYAML))
		})
	}
}

func TestEditDocker(t *testing.T) {
	const orchestratorYAML = "  orchestrator: swarm\n"
	tests := []struct {
		name       string
		dockerYAML string
		change     func(session *session)
		expected   string
	}{
		{
			name:       "from an address to a context",
			dockerYAML: "  host: tcp://vm1:2376\n",
			change:     func(session *session) { session.press("down", "enter"); session.answer("production") },
			expected:   "  context: production\n",
		},
		{
			name:       "from a context to an address",
			dockerYAML: "  context: production\n",
			change:     func(session *session) { session.press("up", "enter"); session.answer("tcp://vm1:2376") },
			expected:   "  host: tcp://vm1:2376\n",
		},
		{
			name:       "from an address to the one of the docker command",
			dockerYAML: "  host: tcp://vm1:2376\n",
			change:     func(session *session) { session.press("up", "enter") },
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			stackManifest := decodeManifest(t, strings.Replace(shopYAML, orchestratorYAML, orchestratorYAML+tc.dockerYAML, 1))
			session := openTestEditor(t, newShopEngine(), stackManifest, ModeEdit)
			session.openLine(questionDocker, "")
			tc.change(session)
			session.press("ctrl+r")
			session.save()
			session.expectSaved()
			expectManifest(t, stackManifest, strings.Replace(shopYAML, orchestratorYAML, orchestratorYAML+tc.expected, 1))
		})
	}
}

// A person adds a bundle and removes another one. What the manifest says of those that stay
// does not change.
func TestEditBundleNames(t *testing.T) {
	stackManifest := decodeManifest(t, shopYAML)
	session := openTestEditor(t, newShopEngine(), stackManifest, ModeEdit)

	session.openLine(questionBundleSource, "")
	session.press("enter", "enter")
	session.expectQuestion(questionBundleNames, "")
	session.answer("database web")
	session.expectQuestion(questionVersion, "")
	expectManifest(t, stackManifest, strings.Replace(shopYAML, "- name: api", "- name: web", 1))
	session.press("enter")
	session.expectQuestion(questionReview, "")

	session.expectText("docker://registry.example.com/shop/web:1.4.0: not found")
	session.save()
	session.expectSaved()
	expectManifest(t, stackManifest, strings.Replace(shopYAML, "- name: api", "- name: web", 1))
}

func TestEditOrchestrator(t *testing.T) {
	stackManifest := decodeManifest(t, strings.Replace(shopYAML, "  volumes:\n    data: {}\n", "  swarm:\n    waitTimeout: 5m\n", 1))
	session := openTestEditor(t, newShopEngine(), stackManifest, ModeEdit)

	session.openLine(questionOrchestrator, "")
	session.expectText("The manifest has settings for swarm. Another choice removes them.")
	session.press("up", "enter")
	session.expectQuestion(questionKubeconfig, "")
	session.press("enter")
	session.answer("/etc/kubeconfig")
	session.expectQuestion(questionKubeContext, "")
	session.answer("production")
	session.expectQuestion(questionVolumeType, "data")
	session.press("ctrl+r")
	session.save()

	session.expectSaved()
	expectManifest(t, stackManifest, strings.Replace(shopYAML,
		"  orchestrator: swarm\n  volumes:\n    data: {}\n",
		"  orchestrator: kubernetes\n  kubernetes:\n    context: production\n    kubeconfig:\n      path: /etc/kubeconfig\n", 1))
}

// Another orchestrator does not understand the settings of the former one.
func TestEditOrchestratorRemovesSettings(t *testing.T) {
	stackManifest := decodeManifest(t, strings.Replace(shopYAML, "  volumes:\n    data: {}\n", "  swarm:\n    waitTimeout: 5m\n", 1))
	session := openTestEditor(t, newShopEngine(), stackManifest, ModeEdit)
	session.openLine(questionOrchestrator, "")
	session.press("up", "up", "enter", "ctrl+r")
	session.save()
	session.expectSaved()
	expectManifest(t, stackManifest, strings.Replace(shopYAML, "  orchestrator: swarm\n  volumes:\n    data: {}\n", "  orchestrator: compose\n", 1))
}

// Kubernetes refuses the address of a Docker, and nemo cannot load an image there.
func TestEditOrchestratorToKubernetes(t *testing.T) {
	const targetYAML = "  orchestrator: swarm\n  volumes:\n    data: {}\n"
	stackManifest := decodeManifest(t, strings.Replace(shopYAML, targetYAML, "  orchestrator: swarm\n  host: tcp://vm1:2376\n  images: load\n", 1))
	session := openTestEditor(t, newShopEngine(), stackManifest, ModeEdit)
	session.openLine(questionOrchestrator, "")
	session.press("up", "enter")
	session.expectQuestion(questionKubeconfig, "")
	session.press("ctrl+r")
	session.expectNoText("docker  ", "images")
	session.save()
	session.expectSaved()
	expectManifest(t, stackManifest, strings.Replace(shopYAML, targetYAML, "  orchestrator: kubernetes\n", 1))
}

// The manifest has the settings of an orchestrator that it forgot to name.
func TestAddMissingOrchestrator(t *testing.T) {
	const targetYAML = "  orchestrator: swarm\n  volumes:\n    data: {}\n"
	stackManifest := decodeManifest(t, strings.Replace(shopYAML, targetYAML, "  swarm:\n    waitTimeout: 5m\n", 1))
	session := openTestEditor(t, newShopEngine(), stackManifest, ModeEdit)
	session.expectText("Errors of the manifest")
	session.openLine(questionOrchestrator, "")
	session.expectText("The manifest has settings for swarm.")
	session.press("up", "enter", "ctrl+r")
	session.save()
	session.expectSaved()
	expectManifest(t, stackManifest, strings.Replace(shopYAML, targetYAML, "  orchestrator: swarm\n  swarm:\n    waitTimeout: 5m\n", 1))
}

func TestKubeconfigWithoutText(t *testing.T) {
	manifestYAML := strings.Replace(shopYAML, "  orchestrator: swarm\n  volumes:\n    data: {}\n", "  orchestrator: kubernetes\n  kubernetes:\n    kubeconfig:\n      env: PROD\n", 1)
	stackManifest := decodeManifest(t, manifestYAML)
	session := openTestEditor(t, newShopEngine(), stackManifest, ModeEdit)
	session.openLine(questionKubeconfig, "")
	session.press("up", "right", "enter", "enter")
	session.expectText("! the text is empty: choose none to remove the value")
	session.press("ctrl+r")
	expectManifest(t, stackManifest, manifestYAML)
}

func TestHostAndContextTogether(t *testing.T) {
	const orchestratorYAML = "  orchestrator: swarm\n"
	stackManifest := decodeManifest(t, strings.Replace(shopYAML, orchestratorYAML, orchestratorYAML+"  host: tcp://vm1:2376\n  context: production\n", 1))
	session := openTestEditor(t, newShopEngine(), stackManifest, ModeEdit)
	session.expectText("Errors of the manifest")
	session.openLine(questionDocker, "")
	session.press("up", "enter")
	session.expectQuestion(questionHost, "")
	session.press("enter", "ctrl+r")
	session.save()
	session.expectSaved()
	expectManifest(t, stackManifest, strings.Replace(shopYAML, orchestratorYAML, orchestratorYAML+"  host: tcp://vm1:2376\n", 1))
}

func TestInstallationListedTwice(t *testing.T) {
	stackManifest := decodeManifest(t, shopYAML+"  - name: api\n    bundle:\n      version: 1.4.0\n")
	session := openTestEditor(t, newShopEngine(), stackManifest, ModeEdit)
	session.openLine(questionBundleSource, "")
	session.press("enter", "enter", "enter")
	session.expectText("! api is given twice")
	session.answer("database api")
	session.press("ctrl+r")
	session.save()
	session.expectSaved()
	expectManifest(t, stackManifest, shopYAML)
}

func TestImagesAgainstTheSuggestion(t *testing.T) {
	folder := t.TempDir()
	stackManifest := &manifest.Manifest{SchemaVersion: manifest.SchemaVersion, Name: "shop"}
	stackManifest.Target.Orchestrator = "compose"
	session := openTestEditor(t, &fakeEngine{}, stackManifest, ModeCreate)
	session.press("down", "enter")
	session.answer(folder)
	session.press("ctrl+r")
	for range 2 {
		session.openLine(questionImages, "")
		if stackManifest.Target.Images == "" {
			session.press("up")
		}
		session.press("enter", "ctrl+r")
	}
	if stackManifest.Target.Images != "registry" {
		t.Errorf("expected the images from their registry, got %q", stackManifest.Target.Images)
	}
}

// nemo up does not look at the type of a volume that the manifest replaces.
func TestVolumeTypeThatNothingUses(t *testing.T) {
	manifestYAML := strings.Replace(shopYAML, "  volumes:\n    data: {}\n", "", 1)
	session := openTestEditor(t, newShopEngine(), decodeManifest(t, manifestYAML), ModeEdit)
	session.expectText("volumes data")
	for _, volumeYAML := range []string{"{external: true}", "{driver: glusterfs}", "{driver_opts: {type: tmpfs}}"} {
		session := openTestEditor(t, newShopEngine(), decodeManifest(t, manifestYAML+"volumes:\n  files: "+volumeYAML+"\n"), ModeEdit)
		session.expectNoText("volumes data")
	}
}

func TestEmptyKubernetesAnswers(t *testing.T) {
	const targetYAML = "  orchestrator: swarm\n  volumes:\n    data: {}\n"
	stackManifest := decodeManifest(t, strings.Replace(shopYAML, targetYAML, "  orchestrator: kubernetes\n  kubernetes:\n    context: production\n    kubeconfig:\n      path: /etc/kubeconfig\n    qps: 50\n", 1))
	session := openTestEditor(t, newShopEngine(), stackManifest, ModeEdit)
	session.openLine(questionKubeconfig, "")
	session.answer("")
	session.expectQuestion(questionKubeContext, "")
	session.answer("")
	session.press("ctrl+r")
	session.save()
	session.expectSaved()
	expectManifest(t, stackManifest, strings.Replace(shopYAML, targetYAML, "  orchestrator: kubernetes\n  kubernetes:\n    qps: 50\n", 1))
}

func TestEditFolder(t *testing.T) {
	folder := t.TempDir()
	nemoEngine := &fakeEngine{bundles: map[string]*engine.BundleInfo{
		formatLayoutAddress(folder, "api"): {Version: "1.4.0"},
		formatLayoutAddress(folder, "web"): {Version: "2.0.0"},
	}}
	if err := os.Mkdir(filepath.Join(folder, "api.oci"), 0o700); err != nil {
		t.Fatal(err)
	}
	manifestYAML := `schemaVersion: 1
name: shop
remote: oci:` + folder + `/{{ .Component }}.oci
target:
  orchestrator: compose
installations:
  - name: api
    bundle:
      version: 1.4.0
  - name: database
    bundle:
      version: 16.2.0
`
	stackManifest := decodeManifest(t, manifestYAML)
	session := openTestEditor(t, nemoEngine, stackManifest, ModeEdit)
	session.openLine(questionBundleSource, "")
	session.press("enter", "enter")
	session.expectText("[x] api 1.4.0", "[x] database not in the folder")
	session.expectNoText("web")

	// The person builds a bundle meanwhile.
	if err := os.Mkdir(filepath.Join(folder, "web.oci"), 0o700); err != nil {
		t.Fatal(err)
	}
	session.press("ctrl+r")
	session.openLine(questionBundleSource, "")
	session.press("enter", "enter")
	session.expectText("[ ] web 2.0.0")

	session.press("enter")
	session.expectQuestion(questionReview, "")
	session.save()
	session.expectSaved()
	expectManifest(t, stackManifest, manifestYAML)
}

func TestRelativeFolder(t *testing.T) {
	stackManifest := &manifest.Manifest{SchemaVersion: manifest.SchemaVersion}
	session := openTestEditor(t, &fakeEngine{}, stackManifest, ModeCreate)
	session.model.openQuestion(question{kind: questionFolder})
	t.Setenv("KIT", "/media/usb")
	session.answer("$KIT/shop")
	if expectedRemote := "oci:" + filepath.FromSlash("/media/usb/shop") + "/{{.Component}}.oci"; stackManifest.Remote != expectedRemote {
		t.Errorf("expected remote %s, got %s", expectedRemote, stackManifest.Remote)
	}
	session.model.openQuestion(question{kind: questionFolder})
	session.answer("kit/")
	if expectedRemote := "oci:" + filepath.Join(getWorkingDirectory(), "kit") + "/{{.Component}}.oci"; stackManifest.Remote != expectedRemote {
		t.Errorf("expected remote %s, got %s", expectedRemote, stackManifest.Remote)
	}
}

// Removing a bundle that another one uses would make a manifest that nobody can save.
func TestRemoveDependency(t *testing.T) {
	manifestYAML := strings.Replace(shopYAML, "- name: api\n", "- name: api\n    dependencies: {db: database}\n", 1)
	stackManifest := decodeManifest(t, manifestYAML)
	session := openTestEditor(t, newShopEngine(), stackManifest, ModeEdit)
	session.openLine(questionBundleSource, "")
	session.press("enter", "enter")
	session.answer("api")
	session.expectText("! api uses database as its dependency db: keep it")
	session.answer("database")
	session.expectQuestion(questionVersion, "")
}

func TestUnknownOrchestrator(t *testing.T) {
	manifestYAML := strings.Replace(shopYAML, "  orchestrator: swarm\n  volumes:\n    data: {}\n", "  orchestrator: nomad\n  nomad:\n    region: eu\n", 1)
	stackManifest := decodeManifest(t, manifestYAML)
	session := openTestEditor(t, newShopEngine(), stackManifest, ModeEdit)
	session.openLine(questionOrchestrator, "")
	session.expectText("> nomad")
	session.press("enter", "ctrl+r")
	session.save()
	session.expectSaved()
	expectManifest(t, stackManifest, manifestYAML)
}

func TestNoOrchestratorIsKept(t *testing.T) {
	session := openTestEditor(t, newShopEngine(), &manifest.Manifest{SchemaVersion: manifest.SchemaVersion}, ModeCreate)
	session.press("ctrl+r")
	session.expectText("not chosen")
	session.openLine(questionOrchestrator, "")
	session.expectText("> compose")
	session.press("down", "down", "down", "enter", "ctrl+r")
	session.expectNoText("not chosen")
	session.openLine(questionOrchestrator, "")
	session.press("enter")
	if orchestrator := session.model.draft.manifest.Target.Orchestrator; orchestrator != "" {
		t.Errorf("expected no orchestrator, got %s", orchestrator)
	}
}

// Only the person who chooses a folder now is told to load the images.
func TestImagesOfFolder(t *testing.T) {
	manifestYAML := strings.Replace(shopYAML, "docker://registry.example.com/shop/{{ .Component }}:{{ .Version }}", "oci:/media/kit/{{ .Component }}.oci", 1)
	stackManifest := decodeManifest(t, manifestYAML)
	session := openTestEditor(t, newShopEngine(), stackManifest, ModeEdit)
	session.openLine(questionImages, "")
	session.press("enter", "ctrl+r")
	session.save()
	session.expectSaved()
	expectManifest(t, stackManifest, manifestYAML)
}

func TestEmptyKubernetesSettings(t *testing.T) {
	stackManifest := decodeManifest(t, strings.Replace(shopYAML, "  orchestrator: swarm\n  volumes:\n    data: {}\n", "  orchestrator: kubernetes\n  kubernetes:\n", 1))
	session := openTestEditor(t, newShopEngine(), stackManifest, ModeEdit)
	session.openLine(questionKubeContext, "")
	session.answer("production")
	session.press("ctrl+r")
	session.expectText("context of the kubeconfig", "production")
}

// Looking at the kinds of a source must not remove it.
func TestKindWithoutText(t *testing.T) {
	stackManifest := decodeManifest(t, shopYAML)
	session := openTestEditor(t, newShopEngine(), stackManifest, ModeEdit)
	session.openLine(questionCredential, "db-password")
	session.press("up", "left", "enter", "enter")
	session.expectText("! the text is empty: choose none to remove the value")
	session.press("ctrl+r")
	expectManifest(t, stackManifest, shopYAML)
}

func TestRemoveEmptyParameter(t *testing.T) {
	stackManifest := decodeManifest(t, strings.Replace(shopYAML, "  region: eu6\n", "  oops: \"\"\n  region: eu6\n", 1))
	session := openTestEditor(t, newShopEngine(), stackManifest, ModeEdit)
	session.openLine(questionParameter, "oops")
	session.press("up", "left", "enter")
	session.expectQuestion(questionReview, "")
	expectManifest(t, stackManifest, shopYAML)
}

// Without a bundle at the remote, there is no version to ask.
func TestRemoteWithoutBundle(t *testing.T) {
	stackManifest := decodeManifest(t, `schemaVersion: 1
name: shop
target:
  orchestrator: compose
installations:
  - name: api
    bundle:
      repository: registry.example.com/shop/api
      version: 1.4.0
`)
	session := openTestEditor(t, newShopEngine(), stackManifest, ModeEdit)
	session.openLine(questionBundleSource, "")
	session.press("enter")
	session.answer("registry.example.com/shop")
	session.expectQuestion(questionBundleNames, "")
	session.press("enter")
	session.expectQuestion(questionReview, "")
}

// The name of an installation whose bundle has its own address.
func TestNameOfAnotherInstallation(t *testing.T) {
	session := openTestEditor(t, newFullEngine(), decodeManifest(t, fullYAML), ModeEdit)
	session.openLine(questionBundleSource, "")
	session.press("enter", "enter")
	session.answer("database api")
	session.expectText("! the stack already has an installation api, whose bundle is elsewhere")
}

// A front end may have its own secrets.
func TestSourceOfAnotherFrontEnd(t *testing.T) {
	session := openTestEditor(t, newFullEngine(), decodeManifest(t, fullYAML), ModeEdit)
	session.openLine(questionCredential, "token")
	session.expectText("[vault]", "> shop/token")
}

// Its other answer must not replace what the manifest says.
func TestVolumeTypeOfManifest(t *testing.T) {
	stackManifest := decodeManifest(t, fullYAML)
	session := openTestEditor(t, newFullEngine(), stackManifest, ModeEdit)
	session.openLine(questionVolumeType, "data")
	session.expectText("[manifest]")
	session.press("right", "left", "enter")
	expectManifest(t, stackManifest, fullYAML)
}
