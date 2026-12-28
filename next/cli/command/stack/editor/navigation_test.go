package editor

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sntns/nemo/next/pkg/manifest"
)

// The manifest still has the former Docker, or none: saving would deploy on another Docker
// than the one that the person started to give.
func TestSaveWithoutChosenDocker(t *testing.T) {
	stackManifest := decodeManifest(t, strings.Replace(shopYAML, "  orchestrator: swarm\n", "  orchestrator: swarm\n  context: production\n", 1))
	session := openTestEditor(t, newShopEngine(), stackManifest, ModeEdit)
	session.openLine(questionDocker, "")
	session.press("up", "enter")
	session.expectQuestion(questionHost, "")
	session.press("ctrl+r")
	session.expectText("no address")

	session.save()

	session.expectText("! first say which Docker, on its line")
	if session.isOver {
		t.Error("expected the editor still open")
	}
}

func TestNarrowTerminal(t *testing.T) {
	nemoEngine := newShopEngine()
	stackManifest := decodeManifest(t, strings.Replace(shopYAML, "version: 1.4.0\n      digest", "version: 9.9.9\n      digest", 1))
	session := openTestEditor(t, nemoEngine, stackManifest, ModeEdit)
	session.model.Update(tea.WindowSizeMsg{Width: 60, Height: 100})
	session.expectText("not found")

	session = openTestEditor(t, nemoEngine, decodeManifest(t, shopYAML), ModeEdit)
	session.model.Update(tea.WindowSizeMsg{Width: 60, Height: 100})
	for _, line := range strings.Split(session.text(), "\n") {
		if ansi.StringWidth(line) > 60 {
			t.Errorf("expected lines of 60 characters at most, got %q", line)
		}
	}
	session.openLine(questionParameter, "region")
	session.answer(strings.Repeat("x", 100) + "END")
	session.openLine(questionParameter, "region")
	session.expectText("END")
}

func TestQuit(t *testing.T) {
	tests := []struct {
		name     string
		keys     []string
		expected bool
	}{
		{name: "esc then y", keys: []string{"esc"}, expected: true},
		{name: "esc then another key", keys: []string{"esc", "enter"}, expected: false},
		{name: "ctrl+c", keys: []string{"ctrl+c"}, expected: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			session := openTestEditor(t, newShopEngine(), decodeManifest(t, shopYAML), ModeEdit)
			session.press(tc.keys...)
			if tc.name == "esc then y" {
				session.expectText("Quit without saving?")
				session.typeText("y")
			}
			if session.isOver != tc.expected {
				t.Errorf("expected the editor closed: %v, got %v", tc.expected, session.isOver)
			}
			if session.model.isSaved {
				t.Error("expected nothing saved")
			}
		})
	}
}

func TestSteps(t *testing.T) {
	session := openTestEditor(t, newShopEngine(), &manifest.Manifest{SchemaVersion: manifest.SchemaVersion}, ModeCreate)
	session.expectText("● Name  ›  ○ Bundles  ›  ○ Target  ›  ○ Review")
	session.answer("shop")
	session.expectText("✓ Name  ›  ● Bundles  ›  ○ Target  ›  ○ Review")
	session.press("ctrl+r")
	session.expectText("✓ Name  ›  ! Bundles  ›  ! Target  ›  ● Review")

	session = openTestEditor(t, newShopEngine(), decodeManifest(t, shopYAML), ModeEdit)
	session.expectText("✓ Bundles  ›  ✓ Target  ›  ✓ Parameters  ›  ✓ Credentials  ›  ● Review")
}

// shift+tab leaves a question without its answer.
func TestGoBack(t *testing.T) {
	stackManifest := decodeManifest(t, shopYAML)
	session := openTestEditor(t, newShopEngine(), stackManifest, ModeEdit)
	session.openLine(questionOrchestrator, "")
	session.press("up", "shift+tab")
	session.expectQuestion(questionReview, "")
	session.save()
	expectManifest(t, stackManifest, shopYAML)

	newManifest := &manifest.Manifest{SchemaVersion: manifest.SchemaVersion}
	session = openTestEditor(t, newShopEngine(), newManifest, ModeCreate)
	session.press("shift+tab")
	session.expectQuestion(questionName, "")
	session.answer("shop")
	session.press("enter")
	session.expectQuestion(questionRegistry, "")
	session.press("shift+tab", "shift+tab")
	session.expectQuestion(questionName, "")
	session.expectText("> shop")
}

// Back on the review, shift+tab goes to the last question, as it does in a new stack.
func TestGoBackFromReview(t *testing.T) {
	session := openTestEditor(t, newShopEngine(), decodeManifest(t, shopYAML), ModeEdit)
	session.openLine(questionParameter, "region")
	session.press("enter")
	session.expectQuestion(questionReview, "")
	session.press("shift+tab")
	session.expectQuestion(questionCredential, "db-password")
}

func TestGivenNameIsNotAsked(t *testing.T) {
	session := openTestEditor(t, newShopEngine(), &manifest.Manifest{SchemaVersion: manifest.SchemaVersion, Name: "shop"}, ModeCreate)
	session.expectQuestion(questionBundleSource, "")
	session.press("ctrl+r")
	for _, line := range session.model.draft.listReviewLines() {
		if line.question != nil && line.question.kind == questionName {
			t.Error("expected no question for the name that the command gave")
		}
	}
}

func TestSmallTerminal(t *testing.T) {
	for _, size := range []tea.WindowSizeMsg{{Width: 60, Height: 18}, {Width: 100, Height: 24}, {Width: 200, Height: 14}} {
		session := openTestEditor(t, newFullEngine(), decodeManifest(t, fullYAML), ModeEdit)
		session.model.Update(size)

		for range 40 {
			text := session.text()
			lines := strings.Split(text, "\n")
			if len(lines) > size.Height {
				t.Fatalf("expected at most %d lines, got %d:\n%s", size.Height, len(lines), text)
			}
			if !strings.Contains(text, " > ") {
				t.Fatalf("expected the cursor on a terminal of %dx%d, got:\n%s", size.Width, size.Height, text)
			}
			session.press("up")
		}
		session.expectText("Name", "more")
	}
}

// No empty line is left where the lines that tell what is hidden would be.
func TestStartAndEndOfReview(t *testing.T) {
	session := openTestEditor(t, newFullEngine(), decodeManifest(t, fullYAML), ModeEdit)
	session.model.Update(tea.WindowSizeMsg{Width: 120, Height: 24})

	lines := session.lines()
	expectedStart := []string{lines[0], "", " Review", "", lines[4]}
	if !slices.Equal(lines[:5], expectedStart) || !strings.HasPrefix(lines[4], "   ↑ ") {
		t.Errorf("expected what is hidden above under the title, got:\n%s", session.text())
	}
	if lines[len(lines)-3] != " >   Save stack shop" || lines[len(lines)-2] != "" {
		t.Errorf("expected the last line just above the keys, got:\n%s", session.text())
	}

	for range 60 {
		session.press("up")
	}
	lines = session.lines()
	if len(lines) != 24 || lines[2] != " Review" || lines[3] != "" || !strings.HasPrefix(lines[4], "     Name ") {
		t.Errorf("expected the first line just under the title, got:\n%s", session.text())
	}
	if !strings.HasPrefix(lines[len(lines)-3], "   ↓ ") {
		t.Errorf("expected what is hidden below above the keys, got:\n%s", session.text())
	}
}

func TestScrollWithMouse(t *testing.T) {
	session := openTestEditor(t, newShopEngine(), decodeManifest(t, shopYAML), ModeEdit)
	if session.model.View().MouseMode == tea.MouseModeNone {
		t.Error("expected the terminal to send the wheel")
	}
	review := session.model.screen.(*reviewScreen)
	lastLine := len(session.model.draft.listReviewLines()) - 1

	session.model.Update(tea.MouseWheelMsg{Button: tea.MouseWheelUp})
	cursor := review.findCursor(session.model.draft.listReviewLines())
	if cursor != lastLine-1 {
		t.Errorf("expected the cursor on line %d, got %d", lastLine-1, cursor)
	}
	session.model.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown})
	cursor = review.findCursor(session.model.draft.listReviewLines())
	if cursor != lastLine {
		t.Errorf("expected the cursor on line %d, got %d", lastLine, cursor)
	}

	session.press("esc")
	session.model.Update(tea.MouseWheelMsg{Button: tea.MouseWheelUp})
	session.expectText("Quit without saving?")
}

// A trackpad sends many events a second: moving the cursor must not read the stack again.
func TestScrollKeepsReviewLines(t *testing.T) {
	session := openTestEditor(t, newShopEngine(), decodeManifest(t, shopYAML), ModeEdit)
	draft := session.model.draft
	linesBefore := draft.listReviewLines()

	session.model.Update(tea.MouseWheelMsg{Button: tea.MouseWheelUp})
	session.press("up", "down")
	_ = session.text()

	if lines := draft.listReviewLines(); &lines[0] != &linesBefore[0] {
		t.Error("expected the lines of the review kept while the cursor moves")
	}
	session.openLine(questionParameter, "region")
	session.answer("eu7")
	session.expectText("region", "eu7")
}

func TestNameOfImportedStack(t *testing.T) {
	stackManifest := decodeManifest(t, shopYAML)
	session := openTestEditor(t, newShopEngine(), stackManifest, ModeImport)
	session.openLine(questionName, "")
	session.answer("taken")
	session.expectText("stack taken already exists: choose another name")
	session.answer("bakery")
	session.expectQuestion(questionReview, "")
	session.openLine(questionName, "")
	session.answer("shop") // the name of the file is the one that an import may replace
	session.openLine(questionName, "")
	session.answer("bakery")
	session.expectText("Import stack bakery")
	session.save()
	session.expectSaved()
	if stackManifest.Name != "bakery" {
		t.Errorf("expected the stack bakery, got %s", stackManifest.Name)
	}
}

// The file gives the name of a stack that is saved: the import replaces it.
func TestTakenNameOfImportedFile(t *testing.T) {
	stackManifest := decodeManifest(t, strings.Replace(shopYAML, "name: shop\n", "name: taken\n", 1))
	session := openTestEditor(t, newShopEngine(), stackManifest, ModeImport)
	session.openLine(questionName, "")
	session.press("enter")
	session.expectQuestion(questionReview, "")
	session.save()
	session.expectSaved()
}

func TestInvalidNameOfImportedStack(t *testing.T) {
	stackManifest := decodeManifest(t, shopYAML)
	stackManifest.Name = "My Shop"
	session := openTestEditor(t, newShopEngine(), stackManifest, ModeImport)
	session.expectText("! Name")
	session.press("enter")
	session.expectQuestion(questionName, "")
	session.answer("my-shop")
	session.save()
	session.expectSaved()
}

// Another name is another stack: that of a saved stack stays.
func TestNameOfSavedStack(t *testing.T) {
	session := openTestEditor(t, newShopEngine(), decodeManifest(t, shopYAML), ModeEdit)
	for _, line := range session.model.draft.listReviewLines() {
		if line.question != nil && line.question.kind == questionName {
			t.Error("expected no question for the name of a saved stack")
		}
	}
}

// nemo up refuses this manifest, and the person still reaches every line below.
func TestCursorOnRepeatedCredential(t *testing.T) {
	const credentialYAML = `
      - name: token
        source:
          env: TOKEN
`
	manifestYAML := shopYAML + "    credentials:" + credentialYAML + strings.TrimPrefix(credentialYAML, "\n")
	session := openTestEditor(t, newShopEngine(), decodeManifest(t, manifestYAML), ModeEdit)
	session.openLineOf(question{kind: questionCredential, name: "token", installation: "api"})
	session.press("shift+tab")
	session.moveToLine(question{kind: questionCredential, name: "db-password"})
	session.save()
	session.expectText("! ", "token")
}
