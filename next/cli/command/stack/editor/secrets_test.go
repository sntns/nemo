package editor

import (
	"slices"
	"strings"
	"testing"

	"github.com/cnabio/cnab-go/bundle/definition"

	tea "charm.land/bubbletea/v2"
)

// The input has one line: it would join the lines of the text.
func TestTextOfSeveralLines(t *testing.T) {
	manifestYAML := strings.Replace(shopYAML, "  region: eu6\n", "  region: |\n    line one\n    line two\n", 1)
	stackManifest := decodeManifest(t, manifestYAML)
	session := openTestEditor(t, newShopEngine(), stackManifest, ModeEdit)
	session.openLine(questionParameter, "region")
	session.expectText("a text of 2 lines: type another one to replace it")
	session.press("enter")
	session.openLine(questionParameter, "region")
	session.answer("eu7")
	session.save()
	session.expectSaved()
	expectManifest(t, stackManifest, strings.Replace(shopYAML, "region: eu6", "region: eu7", 1))
}

func TestSecretsAreHidden(t *testing.T) {
	nemoEngine := newShopEngine()
	manifestYAML := strings.Replace(shopYAML, "  region: eu6", "  region: eu6\n  salt: s3cr3t", 1)

	t.Run("in the review", func(t *testing.T) {
		session := openTestEditor(t, nemoEngine, decodeManifest(t, manifestYAML), ModeEdit)
		session.expectNoText("s3cr3t")
	})
	t.Run("of a credential, when the person looks at the other kinds", func(t *testing.T) {
		session := openTestEditor(t, nemoEngine, decodeManifest(t, manifestYAML), ModeEdit)
		session.openLine(questionCredential, "db-password")
		session.expectNoText("s3cr3t")
		session.press("up")
		for range 4 {
			session.press("right")
			session.expectNoText("s3cr3t")
		}
	})
	t.Run("of a sensitive parameter", func(t *testing.T) {
		session := openTestEditor(t, nemoEngine, decodeManifest(t, manifestYAML), ModeEdit)
		session.openLine(questionParameter, "salt")
		session.expectNoText("s3cr3t")
	})
	t.Run("of a parameter that a bundle that is not read may call sensitive", func(t *testing.T) {
		nemoEngine := newShopEngine()
		delete(nemoEngine.bundles, "docker://registry.example.com/shop/api:1.4.0")
		session := openTestEditor(t, nemoEngine, decodeManifest(t, strings.Replace(shopYAML, "region: eu6", "region: s3cr3t", 1)), ModeEdit)
		session.expectText("api:1.4.0: not found")
		session.expectNoText("s3cr3t")
		session.openLine(questionParameter, "region")
		session.expectNoText("s3cr3t")
	})
	t.Run("of a parameter that an installation calls sensitive", func(t *testing.T) {
		manifestYAML := strings.Replace(shopYAML, "region: eu6", "region: s3cr3t", 1) + "    sensitive: [region]\n"
		session := openTestEditor(t, nemoEngine, decodeManifest(t, manifestYAML), ModeEdit)
		session.expectNoText("s3cr3t")
		session.openLine(questionParameter, "region")
		session.expectNoText("s3cr3t")
	})
	t.Run("of an installation, unless its bundle says that it is no secret", func(t *testing.T) {
		manifestYAML := shopYAML + "    parameters: {salt: s3cr3t, unknown: s3cr3t, log-level: debug}\n"
		session := openTestEditor(t, nemoEngine, decodeManifest(t, manifestYAML), ModeEdit)
		session.expectNoText("s3cr3t")
		session.expectText("debug  (api)", "unknown           its bundle does not declare it  (api)")

		session = openTestEditor(t, nemoEngine, decodeManifest(t, shopYAML+"    credentials: [{name: token, source: {value: s3cr3t}}]\n"), ModeEdit)
		session.expectText("token             its bundle does not declare it  (api)")

		session = openTestEditor(t, &fakeEngine{}, decodeManifest(t, manifestYAML), ModeEdit)
		session.expectNoText("s3cr3t", "debug")
	})
	t.Run("of a credential that an override adds", func(t *testing.T) {
		overrideYAML := `    override: |
      secrets:
        tls-key:
          environment: TLS_KEY
`
		session := openTestEditor(t, nemoEngine, decodeManifest(t, shopYAML+overrideYAML), ModeEdit)
		session.expectText("tls-key           required by api")

		session = openTestEditor(t, nemoEngine, decodeManifest(t, shopYAML+overrideYAML+"    credentials: [{name: tls-key, source: {value: s3cr3t}}]\n"), ModeEdit)
		session.expectText("tls-key           ••••••••  (api)")
		session.expectNoText("s3cr3t", "its bundle does not declare it")

		manifestYAML := strings.Replace(shopYAML, "credentials:\n", "credentials:\n  - name: tls-key\n    source:\n      value: s3cr3t\n", 1) + overrideYAML
		session = openTestEditor(t, nemoEngine, decodeManifest(t, manifestYAML), ModeEdit)
		session.expectNoText("s3cr3t", "no bundle declares it")
	})
	t.Run("of a default", func(t *testing.T) {
		nemoEngine := newShopEngine()
		nemoEngine.bundles["docker://registry.example.com/shop/api:1.4.0"].Parameters[3].Schema.Default = "s3cr3t"
		session := openTestEditor(t, nemoEngine, decodeManifest(t, shopYAML), ModeEdit)
		session.expectNoText(": s3cr3t", "s3cr3t (default)")
		session.openLine(questionParameter, "salt")
		session.expectNoText("s3cr3t")
	})
	t.Run("of a default that an installation calls sensitive", func(t *testing.T) {
		session := openTestEditor(t, nemoEngine, decodeManifest(t, shopYAML+"    sensitive: [log-level]\n"), ModeEdit)
		session.expectNoText("info")
	})
	t.Run("of a parameter that no bundle declares", func(t *testing.T) {
		session := openTestEditor(t, nemoEngine, decodeManifest(t, strings.Replace(shopYAML, "region: eu6", "regoin: s3cr3t", 1)), ModeEdit)
		session.openLine(questionParameter, "regoin")
		session.expectNoText("s3cr3t")
	})
	t.Run("of a parameter whose source is its value", func(t *testing.T) {
		session := openTestEditor(t, nemoEngine, decodeManifest(t, strings.Replace(shopYAML, "region: eu6", "region: {Value: s3cr3t}", 1)), ModeEdit)
		session.expectNoText("s3cr3t")
		session.openLine(questionParameter, "region")
		session.expectNoText("s3cr3t")
	})
	t.Run("of a parameter that an installation calls sensitive, and that its bundle does not declare", func(t *testing.T) {
		manifestYAML := strings.Replace(shopYAML, "region: eu6", "size: 31415", 1) + "    sensitive: [size]\n"
		session := openTestEditor(t, nemoEngine, decodeManifest(t, manifestYAML), ModeEdit)
		session.expectNoText("31415")
		session.openLine(questionParameter, "size")
		session.expectNoText("31415")
	})
	t.Run("of a source whose key has capitals", func(t *testing.T) {
		manifestYAML := strings.Replace(shopYAML, "value: s3cr3t", "Value: s3cr3t", 1)
		stackManifest := decodeManifest(t, manifestYAML)
		session := openTestEditor(t, nemoEngine, stackManifest, ModeEdit)
		session.openLine(questionCredential, "db-password")
		session.expectNoText("s3cr3t")
		session.expectText("[value]")
		session.press("enter")
		session.save()
		expectManifest(t, stackManifest, manifestYAML)
	})
	t.Run("of a bundle that is not read", func(t *testing.T) {
		session := openTestEditor(t, &fakeEngine{}, decodeManifest(t, manifestYAML), ModeEdit)
		session.expectNoText("s3cr3t")
		session.openLine(questionParameter, "salt")
		session.expectNoText("s3cr3t")
	})
}

func (s *session) expectNoText(unexpectedTexts ...string) {
	s.t.Helper()
	text := s.text()
	for _, unexpectedText := range unexpectedTexts {
		if strings.Contains(text, unexpectedText) {
			s.t.Fatalf("expected no %q on the terminal, got:\n%s", unexpectedText, text)
		}
	}
}

func TestPaste(t *testing.T) {
	stackManifest := decodeManifest(t, shopYAML)
	session := openTestEditor(t, newShopEngine(), stackManifest, ModeEdit)
	session.openLine(questionCredential, "db-password")

	session.press("ctrl+u")
	session.model.Update(tea.PasteMsg{Content: "-----BEGIN KEY-----\nabc\n"})
	session.expectText("! this text has several lines: write it to a file")
	session.model.Update(tea.PasteMsg{Content: "new-s3cr3t\n"})
	session.expectNoText("!  ")
	session.press("enter")
	session.save()

	session.expectSaved()
	expectManifest(t, stackManifest, strings.Replace(shopYAML, "s3cr3t", "new-s3cr3t", 1))
}

// Without this, a password would become the path of a file, and be shown.
func TestPasteBeforeKindIsChosen(t *testing.T) {
	stackManifest := decodeManifest(t, strings.Replace(shopYAML, "credentials:\n  - name: db-password\n    source:\n      value: s3cr3t\n", "", 1))
	session := openTestEditor(t, newShopEngine(), stackManifest, ModeEdit)
	session.openLine(questionCredential, "db-password")

	session.model.Update(tea.PasteMsg{Content: "s3cr3t"})

	session.expectText("! choose first what the text is, then press enter")
	session.expectNoText("s3cr3t")
}

// A manifest and a bundle come from somebody else: they may have escape sequences.
func TestEscapeSequences(t *testing.T) {
	nemoEngine := newShopEngine()
	nemoEngine.bundles["docker://registry.example.com/shop/database:1.4.0"].Parameters[1].Description = "Where\x1b[2J the\ndata is"
	session := openTestEditor(t, nemoEngine, decodeManifest(t, strings.Replace(shopYAML, "region: eu6", `region: "eu6\e[2J\e]0;owned\a"`, 1)), ModeEdit)

	check := func() {
		t.Helper()
		content := session.model.View().Content
		if strings.Contains(content, "\x1b[2J") || strings.Contains(content, "\x1b]0;") {
			t.Errorf("expected no escape sequence of the manifest or of the bundle, got %q", content)
		}
	}
	check()
	session.openLine(questionParameter, "region")
	check()

	manifestYAML := strings.NewReplacer(
		"docker://registry.example.com/shop/", `"docker://registry.example.com/\e[2J/`,
		"{{ .Version }}", `{{ .Version }}"`,
	).Replace(shopYAML) + `    parameters: {"a\e[2J": debug}` + "\n"
	session = openTestEditor(t, nemoEngine, decodeManifest(t, manifestYAML), ModeEdit)
	check()
	session.openLine(questionBundleSource, "")
	check()
	session.model.problem = "a problem\x1b[2J"
	check()

	session = openTestEditor(t, nemoEngine, decodeManifest(t, strings.Replace(shopYAML, "orchestrator: swarm", `orchestrator: "nomad\e[2J"`, 1)), ModeEdit)
	session.openLine(questionOrchestrator, "")
	check()
}

func TestTextsThatDeceive(t *testing.T) {
	t.Run("a source of the manifest", func(t *testing.T) {
		manifestYAML := strings.Replace(shopYAML, "value: s3cr3t", `"vault\eP1;x\e\\": "tok\u202Een"`, 1)
		session := openTestEditor(t, newShopEngine(), decodeManifest(t, manifestYAML), ModeEdit)
		for range 2 {
			content := session.model.View().Content
			if strings.Contains(content, "\x1bP") || strings.Contains(content, "\u202e") {
				t.Fatalf("expected no control character of the manifest, got %q", content)
			}
			if session.model.question.kind == questionReview {
				session.openLine(questionCredential, "db-password")
			}
		}
	})
	t.Run("a folder", func(t *testing.T) {
		if line := formatReading("the bundles of /kit\x1bPx"); strings.Contains(line, "\x1b") {
			t.Errorf("expected no control character, got %q", line)
		}
	})
	t.Run("a long description", func(t *testing.T) {
		nemoEngine := newShopEngine()
		database := nemoEngine.bundles["docker://registry.example.com/shop/database:1.4.0"]
		database.Parameters[1].Description = strings.Repeat("word ", 1000)
		database.Parameters[1].Required = true
		database.Parameters[1].Schema = &definition.Schema{Type: "string", Default: "a\n FAKE LINE " + strings.Repeat("x", 1000)}
		session := openTestEditor(t, nemoEngine, decodeManifest(t, strings.Replace(shopYAML, "  region: eu6", "  size: 2", 1)), ModeEdit)
		session.openLine(questionParameter, "region")
		session.model.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
		lines := strings.Split(session.text(), "\n")
		if len(lines) > 24 {
			t.Errorf("expected at most 24 lines, got %d", len(lines))
		}
		session.expectText("> a  FAKE LINE", "For database, api.")

		database.Parameters[1].Schema.Enum = slices.Repeat([]any{"eu6"}, 1000)
		if lines := strings.Split(session.text(), "\n"); len(lines) > 24 {
			t.Errorf("expected at most 24 lines with many allowed values, got %d", len(lines))
		}
	})
}
