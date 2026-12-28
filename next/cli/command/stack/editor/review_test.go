package editor

import (
	"slices"
	"strings"
	"testing"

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

// The value of an installation wins over that of the stack, so nothing is missing.
func TestReviewInputsOfInstallations(t *testing.T) {
	nemoEngine := newShopEngine()
	api := nemoEngine.bundles["docker://registry.example.com/shop/api:1.4.0"]
	api.Parameters = []engine.BundleValue{
		{Name: "domain", Required: true},
		{Name: "schema-version", Required: true, ApplyTo: []string{"upgrade"}},
	}
	api.Credentials = []engine.BundleValue{{Name: "api-token", Required: true}}
	manifestYAML := shopYAML + "    parameters: {domain: shop.example.com}\n    credentials: [{name: api-token, source: {env: API_TOKEN}}]\n"
	session := openTestEditor(t, nemoEngine, decodeManifest(t, manifestYAML), ModeEdit)

	for questionName, expectedValue := range map[question]string{
		{kind: questionParameter, name: "domain"}:         "given by api",
		{kind: questionParameter, name: "schema-version"}: "required by api",
		{kind: questionCredential, name: "api-token"}:     "given by api",
	} {
		lines := session.model.draft.listReviewLines()
		index := slices.IndexFunc(lines, func(line reviewLine) bool { return line.question != nil && *line.question == questionName })
		if index < 0 || lines[index].value != expectedValue {
			t.Errorf("%v: expected %q, got:\n%s", questionName, expectedValue, session.text())
		}
	}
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
