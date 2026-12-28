package editor

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/cnabio/cnab-go/bundle/definition"

	"github.com/sntns/nemo/next/pkg/engine"
	"github.com/sntns/nemo/next/pkg/manifest"
)

// fullYAML has each field of a manifest.
const fullYAML = `schemaVersion: 1
name: shop
records: s3://state/nemo
history: 7
remote: docker://registry.example.com/shop/{{ .Component }}:{{ .Version }}
target:
  orchestrator: swarm
  host: tcp://vm1:2376
  tls:
    ca:
      path: /certs/ca.pem
    key:
      value: s3cr3t-key
  socket: /run/docker.sock
  images: registry
  volumes:
    data:
      driver: glusterfs
  swarm:
    waitTimeout: 5m
installer:
  driver: kubernetes
  deadline: 30m
  kubernetes:
    namespace: nemo
parameters:
  region: eu6
  motd: |
    first line
    second line
credentials:
  - name: token
    source:
      vault: shop/token
networks:
  back:
    driver: overlay
volumes:
  media:
    external: true
installations:
  - name: database
    bundle:
      version: 16.2.0
  - name: api
    bundle:
      repository: vendor.example.com/api
      version: 1.4.0
      digest: sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa
    parameters:
      log-level: debug
      admin-password: s3cr3t-admin
    credentials:
      - name: api-token
        source:
          value: s3cr3t-token
    sensitive:
      - admin-password
    override: |
      services:
        api:
          read_only: true
    dependencies:
      db: database
  - name: local
    bundle:
      file: /bundles/local/bundle.json
  - name: mail
    external:
      repository: registry.example.com/shop/mail
      outputs:
        address:
          env: MAIL_ADDRESS
`

func newFullEngine() *fakeEngine {
	localBundleFile, _ := filepath.Abs("/bundles/local/bundle.json")
	textSchema := &definition.Schema{Type: "string"}
	return &fakeEngine{
		bundles: map[string]*engine.BundleInfo{
			"docker://registry.example.com/shop/database:16.2.0": {
				Version:     "16.2.0",
				Parameters:  []engine.BundleValue{{Name: "region", Schema: textSchema}, {Name: "motd", Schema: textSchema}},
				VolumeTypes: map[string]string{"files": "data"},
			},
			"docker://vendor.example.com/api:1.4.0": {
				Version:     "1.4.0",
				Parameters:  []engine.BundleValue{{Name: "log-level", Schema: textSchema}, {Name: "admin-password", Schema: textSchema}},
				Credentials: []engine.BundleValue{{Name: "token", Required: true}, {Name: "api-token", Required: true}},
			},
			localBundleFile: {Version: "0.1.0"},
		},
		tags: map[string][]string{
			"docker://registry.example.com/shop/database": {"16.2.0", "17.0.0"},
			"docker://vendor.example.com/api":             {"1.4.0", "1.5.0"},
		},
	}
}

// A person who opens every question of a manifest and presses enter changes nothing.
func TestAnswersThatDoNotChange(t *testing.T) {
	differentVersionsYAML := strings.Replace(fullYAML, "  - name: local\n", "  - name: web\n    bundle:\n      version: 1.4.0\n  - name: local\n", 1)
	tests := []struct {
		name         string
		manifestYAML string
	}{
		{name: "every field", manifestYAML: fullYAML},
		{name: "bundles with different versions", manifestYAML: differentVersionsYAML},
		{name: "another remote", manifestYAML: strings.Replace(fullYAML, "/shop/{{ .Component }}:", "/shop/bundle-{{ .Component }}:", 1)},
		{name: "context", manifestYAML: strings.Replace(fullYAML, "host: tcp://vm1:2376", "context: production", 1)},
		{name: "images by default", manifestYAML: strings.Replace(fullYAML, "  images: registry\n", "", 1)},
		{name: "kubernetes", manifestYAML: strings.NewReplacer(
			"orchestrator: swarm", "orchestrator: kubernetes",
			"  swarm:\n    waitTimeout: 5m\n", "  kubernetes:\n    context: production\n    kubeconfig:\n      env: SHOP_KUBECONFIG\n    qps: 50\n",
		).Replace(fullYAML)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			stackManifest := decodeManifest(t, tc.manifestYAML)
			session := openTestEditor(t, newFullEngine(), stackManifest, ModeEdit)

			openedCount := 0
			for _, line := range session.model.draft.listReviewLines() {
				if line.question == nil {
					continue
				}
				session.openLine(line.question.kind, line.question.name)
				for session.model.question.kind != questionReview {
					session.press("enter")
					if session.model.problem != "" {
						t.Fatalf("question %v refuses its own answer:\n%s", session.model.question, session.text())
					}
				}
				openedCount++
			}
			session.save()

			session.expectSaved()
			if openedCount < 10 {
				t.Errorf("expected at least 10 questions, got %d", openedCount)
			}
			expectManifest(t, stackManifest, tc.manifestYAML)
		})
	}
}

// A new field of the manifest must be in the review, or a person would not know that the
// stack has it. Add here what the review shows of it.
func TestReviewShowsEveryField(t *testing.T) {
	const notShown = ""
	expectedTexts := map[string]string{
		"Manifest.SchemaVersion": notShown,
		"Manifest.Name":          "stack shop",
		"Manifest.Target":        "Target",
		"Manifest.Records":       "s3://state/nemo",
		"Manifest.Remote":        "docker://registry.example.com/shop/{{ .Component }}:{{ .Version }}",
		"Manifest.Installer":     "installer.driver",
		"Manifest.Parameters":    "eu6",
		"Manifest.Credentials":   "vault shop/token",
		"Manifest.Networks":      "back",
		"Manifest.Volumes":       "media",
		"Manifest.History":       "7 runs",
		"Manifest.Installations": "16.2.0",
		"Manifest.BaseDirectory": notShown,
		"Manifest.File":          notShown,

		"Target.Orchestrator": "swarm",
		"Target.Host":         "tcp://vm1:2376",
		"Target.Context":      notShown, // it cannot be with Host
		"Target.TLS":          "ca path /certs/ca.pem, key ••••••••",
		"Target.Socket":       "/run/docker.sock",
		"Target.Images":       "pulled by the target",
		"Target.Volumes":      "volumes data",
		"Target.Settings":     "target.swarm",

		"Installer.Driver":   "installer.driver",
		"Installer.Deadline": "30m0s",
		"Installer.Settings": "installer.kubernetes",

		"Installation.Name":         "database",
		"Installation.Bundle":       "vendor.example.com/api 1.4.0",
		"Installation.Parameters":   "parameter log-level",
		"Installation.Credentials":  "credential api-token",
		"Installation.Sensitive":    "sensitive",
		"Installation.Override":     "a compose document of 3 lines",
		"Installation.Dependencies": "dependency db",
		"Installation.External":     "external registry.example.com/shop/mail",

		"BundleRef.Repository": "vendor.example.com/api",
		"BundleRef.Version":    "1.4.0",
		"BundleRef.Digest":     "sha256:aaaa",
		"BundleRef.File":       filepath.FromSlash("/bundles/local/bundle.json"),

		"External.Repository": "registry.example.com/shop/mail",
		"External.Outputs":    "env MAIL_ADDRESS",
	}
	session := openTestEditor(t, newFullEngine(), decodeManifest(t, fullYAML), ModeEdit)

	for _, structure := range []any{
		manifest.Manifest{},
		manifest.Target{},
		manifest.Installer{},
		manifest.Installation{},
		manifest.BundleRef{},
		manifest.External{},
	} {
		structureType := reflect.TypeOf(structure)
		for i := range structureType.NumField() {
			fieldName := structureType.Name() + "." + structureType.Field(i).Name
			expectedText, isKnown := expectedTexts[fieldName]
			if !isKnown {
				t.Errorf("the review does not know %s: show it, then add it to this test", fieldName)
				continue
			}
			if !strings.Contains(session.text(), expectedText) {
				t.Errorf("%s: expected %q in the review, got:\n%s", fieldName, expectedText, session.text())
			}
		}
	}
	if strings.Contains(session.text(), "s3cr3t") {
		t.Errorf("expected no secret in the review, got:\n%s", session.text())
	}
}
