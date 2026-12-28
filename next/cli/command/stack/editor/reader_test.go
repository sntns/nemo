package editor

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/sntns/nemo/next/pkg/engine"
	"github.com/sntns/nemo/next/pkg/manifest"
)

// The digest of a bundle.json is not in its address.
func TestReadFileWithDigest(t *testing.T) {
	nemoEngine := newShopEngine()
	manifestYAML := strings.Replace(shopYAML, "docker://registry.example.com/shop/{{ .Component }}:{{ .Version }}", "/kit/{{ .Component }}/bundle.json", 1)
	openTestEditor(t, nemoEngine, decodeManifest(t, manifestYAML), ModeEdit)
	expectedAddress, err := filepath.Abs("/kit/database/bundle.json")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(nemoEngine.readAddresses, expectedAddress) {
		t.Errorf("expected %s read, got %v", expectedAddress, nemoEngine.readAddresses)
	}
}

func TestVersionThatTheRegistryLacks(t *testing.T) {
	nemoEngine := newShopEngine()
	nemoEngine.tags["docker://registry.example.com/shop/database"] = []string{"1.3.0"}
	stackManifest := decodeManifest(t, shopYAML)
	session := openTestEditor(t, nemoEngine, stackManifest, ModeEdit)
	session.openLine(questionVersion, "database")
	session.expectText("> 1.4.0   of the manifest, not in the registry")
	session.press("enter")
	expectManifest(t, stackManifest, shopYAML)
}

// The person answers before the registry or the disk does.
func TestAnswerWhileReading(t *testing.T) {
	enter := keysByName["enter"]
	t.Run("the versions", func(t *testing.T) {
		session := openTestEditor(t, newShopEngine(), decodeManifest(t, shopYAML), ModeEdit)
		session.moveToLine(question{kind: questionVersion, name: "database"})
		session.model.Update(enter)
		session.expectText("Reading the versions of registry.example.com/shop/database")
		session.model.Update(enter)
		session.expectText("! nemo is still reading the versions")
	})
	t.Run("the folder", func(t *testing.T) {
		manifestYAML := strings.Replace(shopYAML, "docker://registry.example.com/shop/{{ .Component }}:{{ .Version }}", "oci:/media/kit/{{ .Component }}.oci", 1)
		session := openTestEditor(t, newShopEngine(), decodeManifest(t, manifestYAML), ModeEdit)
		session.openLine(questionBundleSource, "")
		session.press("enter")
		session.model.Update(enter)
		session.expectText("Reading the bundles of ", filepath.FromSlash("/media/kit"))
		session.model.Update(enter)
		session.expectText("! nemo is still reading the folder")
	})
}

// The person opens a line of the review before the bundle that declares it is read.
func TestInputOpenedWhileReading(t *testing.T) {
	manifestYAML := shopYAML + `    parameters:
      log-level: debug
    credentials:
      - name: token
        source:
          env: TOKEN
`
	nemoEngine := newShopEngine()
	api := nemoEngine.bundles["docker://registry.example.com/shop/api:1.4.0"]
	api.Credentials = []engine.BundleValue{{Name: "token", Description: "The token of the API"}}
	tests := []struct {
		question     question
		expectedText string
	}{
		{question: question{kind: questionParameter, name: "log-level", installation: "api"}, expectedText: "By default: info."},
		{question: question{kind: questionParameter, name: "region"}, expectedText: "For "},
		{question: question{kind: questionCredential, name: "token", installation: "api"}, expectedText: "The token of the API."},
		{question: question{kind: questionCredential, name: "db-password"}, expectedText: "For "},
	}
	for _, tc := range tests {
		t.Run(tc.question.name, func(t *testing.T) {
			options := Options{Mode: ModeEdit, IsNameTaken: func(string) bool { return false }}
			session := &session{
				t:      t,
				engine: nemoEngine,
				model:  newModel(newDraft(t.Context(), nemoEngine, decodeManifest(t, manifestYAML), options)),
			}
			session.model.Update(tea.WindowSizeMsg{Width: 200, Height: 200})
			readCommand := session.model.Init()
			session.moveToLine(tc.question)
			session.model.Update(keysByName["enter"])
			session.expectNoText("declare")

			session.run(readCommand)

			session.expectQuestionOf(tc.question)
			session.expectText(tc.expectedText)
			session.expectNoText("declare")
		})
	}
}

func TestVersionsWithPrefix(t *testing.T) {
	nemoEngine := newShopEngine()
	nemoEngine.tags["docker://registry.example.com/shop/database"] = []string{"v1.4.0", "v1.5.0", "1.6.0", "v1", "v1.5"}
	manifestYAML := strings.Replace(shopYAML, ":{{ .Version }}", ":v{{ .Version }}", 1)
	stackManifest := decodeManifest(t, manifestYAML)
	session := openTestEditor(t, nemoEngine, stackManifest, ModeEdit)
	session.openLine(questionVersion, "database")
	session.expectText("   1.5.0\n > 1.4.0")
	session.expectNoText("not in the registry", "1.6.0", " 1\n", " 1.5\n")
	session.press("up", "enter")
	installation, _ := stackManifest.FindInstallation("database")
	if installation.Bundle.Version != "1.5.0" {
		t.Errorf("expected version 1.5.0, got %s", installation.Bundle.Version)
	}
}

// The tag may have moved since the manifest was written: the digest gives the bundle that
// nemo up installs.
func TestReadBundleByDigest(t *testing.T) {
	nemoEngine := newShopEngine()
	openTestEditor(t, nemoEngine, decodeManifest(t, shopYAML), ModeEdit)
	expectedAddress := "docker://registry.example.com/shop/database:1.4.0@sha256:" + strings.Repeat("a", 64)
	if !slices.Contains(nemoEngine.readAddresses, expectedAddress) {
		t.Errorf("expected %s read, got %v", expectedAddress, nemoEngine.readAddresses)
	}
}

// The person may run docker login, then answer again.
func TestReadAgainAfterError(t *testing.T) {
	nemoEngine := newShopEngine()
	databaseAddress := "docker://registry.example.com/shop/database:1.4.0"
	database := nemoEngine.bundles[databaseAddress]
	delete(nemoEngine.bundles, databaseAddress)
	session := openTestEditor(t, nemoEngine, decodeManifest(t, shopYAML), ModeEdit)
	session.expectText("! Bundles", ": not found")

	nemoEngine.bundles[databaseAddress] = database
	nemoEngine.readAddresses = nil
	session.openLine(questionBundleSource, "")
	session.press("enter", "enter", "enter", "enter")

	session.expectQuestion(questionReview, "")
	session.expectText("✓ Bundles")
	if expectedAddresses := []string{databaseAddress + "@sha256:" + strings.Repeat("a", 64)}; !slices.Equal(nemoEngine.readAddresses, expectedAddresses) {
		t.Errorf("expected %v read again, got %v", expectedAddresses, nemoEngine.readAddresses)
	}
}

func TestReadVersionsAgainAfterError(t *testing.T) {
	nemoEngine := newShopEngine()
	tags := nemoEngine.tags
	nemoEngine.tags = nil
	session := openTestEditor(t, nemoEngine, decodeManifest(t, shopYAML), ModeEdit)
	session.openLine(questionVersion, "database")
	session.expectText("The versions cannot be listed: ", "this registry does not list its tags")

	nemoEngine.tags = tags
	session.press("ctrl+r")
	session.openLine(questionBundleSource, "")
	session.press("enter", "enter", "enter")
	session.expectQuestion(questionVersion, "")
	session.expectText("1.3.0")
}

func TestMissingFolder(t *testing.T) {
	stackManifest := &manifest.Manifest{SchemaVersion: manifest.SchemaVersion, Name: "shop"}
	session := openTestEditor(t, &fakeEngine{}, stackManifest, ModeCreate)
	session.press("down", "enter")
	session.answer(filepath.Join(t.TempDir(), "missing"))
	session.expectQuestion(questionLayouts, "")
	session.expectText("missing does not exist")
}
