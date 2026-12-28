package editor

import (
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
