package editor

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/sntns/nemo/next/pkg/engine"
)

// A value that is missing can be given to nemo up: the review shows it, and saves.
func TestReviewIncompleteStack(t *testing.T) {
	stackManifest := decodeManifest(t, strings.NewReplacer(
		"  region: eu6", "  regoin: eu6",
		"      value: s3cr3t", "      env: DB_PASSWORD",
		"  volumes:\n    data: {}\n", "",
		"db-password", "db-pasword",
	).Replace(shopYAML))
	session := openTestEditor(t, newShopEngine(), stackManifest, ModeImport)

	session.expectText(
		"! Parameters", "! Credentials", "! Target", "✓ Bundles",
		"required by database, api",
		"a bundle uses this type: say what it is",
		"no bundle declares it",
		"Import stack shop",
	)
	reviewLines := session.model.draft.listReviewLines()
	review := session.model.screen.(*reviewScreen)
	if cursorLine := reviewLines[review.findCursor(reviewLines)]; cursorLine.label != "volumes data" {
		t.Errorf("expected the cursor on the first line to answer, got %+v", cursorLine)
	}
	session.save()
	session.expectSaved()
}

// The value of an installation wins over that of the stack, so nothing is missing. It is with
// the values of the stack, and says which installation it is for.
func TestReviewInputsOfInstallations(t *testing.T) {
	nemoEngine := newShopEngine()
	api := nemoEngine.bundles["docker://registry.example.com/shop/api:1.4.0"]
	api.Parameters = []engine.BundleValue{
		{Name: "domain", Required: true},
		{Name: "region", Required: true},
		{Name: "schema-version", Required: true, ApplyTo: []string{"upgrade"}},
	}
	api.Credentials = []engine.BundleValue{{Name: "api-token", Required: true}, {Name: "db-password", Required: true}}
	manifestYAML := shopYAML + `    parameters:
      domain: shop.example.com
      region: us1
      unknown: s3cr3t
    credentials:
      - name: api-token
        source:
          env: API_TOKEN
      - name: old-token
        source:
          env: OLD_TOKEN
`
	session := openTestEditor(t, nemoEngine, decodeManifest(t, manifestYAML), ModeEdit)

	expectedLines := []string{
		"    Parameters",
		"      domain          shop.example.com  (api)",
		"      region          eu6",
		"      region          us1  (api)",
		"!   schema-version  required by api",
		"      size            10 (default)",
		"!   unknown         its bundle does not declare it  (api)",
		"    Credentials",
		"      api-token       env API_TOKEN  (api)",
		"      db-password     ••••••••",
		"!   old-token       its bundle does not declare it  (api)",
	}
	lines := session.lines()
	for i := range lines {
		lines[i] = strings.TrimSpace(strings.Replace(lines[i], ">", " ", 1))
	}
	start := slices.Index(lines, "Parameters")
	if start < 0 || start+len(expectedLines) > len(lines) {
		t.Fatalf("expected the parameters and the credentials, got:\n%s", session.text())
	}
	for i, expectedLine := range expectedLines {
		if lines[start+i] != strings.TrimSpace(expectedLine) {
			t.Errorf("expected the line %q, got %q", strings.TrimSpace(expectedLine), lines[start+i])
		}
	}
	session.expectText("! Parameters", "! Credentials", "✓ Bundles")
	session.expectNoText("parameter domain", "credential api-token", "s3cr3t")
}

// A long value is cut, and not the installation that it is for.
func TestReviewInstallationOfLongValue(t *testing.T) {
	manifestYAML := shopYAML + "    parameters:\n      log-level: " + strings.Repeat("long", 50) + "\n"
	session := openTestEditor(t, newShopEngine(), decodeManifest(t, manifestYAML), ModeEdit)
	session.model.Update(tea.WindowSizeMsg{Width: 60, Height: 200})

	session.expectText("…  (api)")
}

func TestEditInputsOfInstallation(t *testing.T) {
	manifestYAML := shopYAML + `    parameters:
      log-level: debug
    credentials:
      - name: token
        source:
          env: TOKEN
`
	nemoEngine := newShopEngine()
	api := nemoEngine.bundles["docker://registry.example.com/shop/api:1.4.0"]
	api.Credentials = []engine.BundleValue{{Name: "token", Description: "The token of the API", Required: true}}
	tests := []struct {
		name          string
		question      question
		expectedTexts []string
		answer        string
		replaces      []string
	}{
		{
			name:          "a parameter",
			question:      question{kind: questionParameter, name: "log-level", installation: "api"},
			expectedTexts: []string{"Parameter log-level of api", "By default: info. One of: debug, info.", "> debug"},
			answer:        "info",
			replaces:      []string{"log-level: debug", "log-level: info"},
		},
		{
			name:     "a parameter to remove",
			question: question{kind: questionParameter, name: "log-level", installation: "api"},
			replaces: []string{"    parameters:\n      log-level: debug\n", ""},
		},
		{
			name:          "a credential",
			question:      question{kind: questionCredential, name: "token", installation: "api"},
			expectedTexts: []string{"Credential token of api", "The token of the API.", "TOKEN"},
			answer:        "API_TOKEN",
			replaces:      []string{"env: TOKEN", "env: API_TOKEN"},
		},
		{
			name:     "a credential to remove",
			question: question{kind: questionCredential, name: "token", installation: "api"},
			replaces: []string{"    credentials:\n      - name: token\n        source:\n          env: TOKEN\n", ""},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			stackManifest := decodeManifest(t, manifestYAML)
			session := openTestEditor(t, nemoEngine, stackManifest, ModeEdit)
			session.openLineOf(tc.question)
			session.expectText(tc.expectedTexts...)
			session.answer(tc.answer)
			session.expectQuestion(questionReview, "")
			session.save()

			session.expectSaved()
			expectManifest(t, stackManifest, strings.NewReplacer(tc.replaces...).Replace(manifestYAML))
		})
	}
}

func TestEditUndeclaredInputOfInstallation(t *testing.T) {
	stackManifest := decodeManifest(t, shopYAML+"    parameters:\n      unknown: s3cr3t\n")
	session := openTestEditor(t, newShopEngine(), stackManifest, ModeEdit)
	session.openLineOf(question{kind: questionParameter, name: "unknown", installation: "api"})
	session.expectText("Its bundle does not declare it, so nemo up refuses it. Choose none to remove it.")
	session.expectNoText("s3cr3t")
	session.answer("")
	session.save()
	expectManifest(t, stackManifest, shopYAML)
}

func TestReviewInvalidManifest(t *testing.T) {
	stackManifest := decodeManifest(t, strings.Replace(shopYAML, "  - name: api\n    bundle:\n", "  - name: api\n    dependencies: {db: databse}\n    bundle:\n", 1))
	session := openTestEditor(t, newShopEngine(), stackManifest, ModeEdit)

	session.save()

	session.expectText("dependency db is bound to databse, which is not an installation of the stack")
	if session.isOver || session.model.isSaved {
		t.Error("expected the editor still open")
	}
}

// The person sees every mistake of the manifest, and not only the first one when they save.
func TestReviewErrors(t *testing.T) {
	stackManifest := decodeManifest(t, strings.NewReplacer("name: api", "name: Api", "history: 7", "").Replace(shopYAML)+"history: -1\n")
	session := openTestEditor(t, newShopEngine(), stackManifest, ModeEdit)
	session.expectText("Errors of the manifest", "history: expected a number of runs", "Api: invalid name")
}

func TestReviewDependencies(t *testing.T) {
	newEngine := func() *fakeEngine {
		nemoEngine := newShopEngine()
		api := nemoEngine.bundles["docker://registry.example.com/shop/api:1.4.0"]
		api.Dependencies = []engine.BundleDependency{{Alias: "db", Bundle: "registry.example.com/shop/database", Versions: []string{"1.x"}}}
		nemoEngine.bundles["docker://registry.example.com/shop/database:2.0.0"] = &engine.BundleInfo{Version: "2.0.0"}
		return nemoEngine
	}
	twoDatabasesYAML := shopYAML + "  - name: archive\n    bundle:\n      repository: registry.example.com/shop/database\n      version: 1.4.0\n"
	tests := []struct {
		name         string
		manifestYAML string
		expected     string
	}{
		{name: "provided", manifestYAML: shopYAML},
		{
			name:         "provided by the installation that has the name of the bundle",
			manifestYAML: strings.Replace(shopYAML, "  - name: database\n    bundle:\n", "  - name: database\n    bundle:\n      repository: mirror.example.com/database\n", 1),
		},
		{
			name:         "provided by nothing",
			manifestYAML: strings.Replace(shopYAML, "- name: database", "- name: db", 1),
			expected:     "needs registry.example.com/shop/database, which the stack does not install",
		},
		{
			name:         "provided by two installations",
			manifestYAML: twoDatabasesYAML,
			expected:     "needs one of database, archive: say which one in dependencies, in the manifest",
		},
		{
			name:         "in a version that the bundle refuses",
			manifestYAML: strings.Replace(shopYAML, "version: 1.4.0\n      digest: sha256:"+strings.Repeat("a", 64), "version: 2.0.0", 1),
			expected:     "cannot use database: version 2.0.0 is not in the allowed ranges 1.x",
		},
		{
			name:         "given by the manifest in a version that the bundle refuses",
			manifestYAML: strings.Replace(strings.Replace(twoDatabasesYAML, "- name: api\n", "- name: api\n    dependencies: {db: archive}\n", 1), "/database\n      version: 1.4.0", "/database\n      version: 2.0.0", 1),
			expected:     "cannot use archive: version 2.0.0 is not in the allowed ranges 1.x",
		},
		{
			name:         "given by the manifest under another name",
			manifestYAML: strings.Replace(shopYAML, "- name: api\n", "- name: api\n    dependencies: {dbb: database}\n", 1),
			expected:     "dependency dbb  its bundle does not declare it",
		},
		{
			name:         "given by the manifest",
			manifestYAML: strings.Replace(twoDatabasesYAML, "- name: api\n", "- name: api\n    dependencies: {db: archive}\n", 1),
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			session := openTestEditor(t, newEngine(), decodeManifest(t, tc.manifestYAML), ModeEdit)
			if tc.expected == "" {
				session.expectNoText("needs ", "cannot use ", "does not declare")
				return
			}
			session.expectText(tc.expected, "! Bundles")
		})
	}
}

func TestReviewTargetThatNothingUses(t *testing.T) {
	manifestYAML := strings.Replace(shopYAML, "  orchestrator: swarm\n  volumes:\n    data: {}\n",
		"  orchestrator: kubernetes\n  host: tcp://vm1:2376\n  images: load\n  kubernetes:\n    context: [production]\n    kubeconfig: /home/me/config\n", 1)
	session := openTestEditor(t, newShopEngine(), decodeManifest(t, manifestYAML+"installer:\n  driver: kubernetes\n"), ModeEdit)
	session.expectText("!   docker", "tcp://vm1:2376, which nemo up refuses for kubernetes", "loaded by nemo, which this target does not support", "target.kubernetes.context: ", "target.kubernetes.kubeconfig: ")
}
