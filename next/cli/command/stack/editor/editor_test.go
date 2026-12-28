package editor

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sntns/nemo/next/pkg/engine"
	"github.com/sntns/nemo/next/pkg/manifest"
)

// fakeEngine has bundles by address and tags by repository.
type fakeEngine struct {
	bundles map[string]*engine.BundleInfo
	tags    map[string][]string
	// readAddresses are the bundles that the editor read, in any order.
	readAddresses []string
}

func (e *fakeEngine) InspectBundle(_ context.Context, address string) (*engine.BundleInfo, error) {
	e.readAddresses = append(e.readAddresses, address)
	taggedAddress, _, _ := strings.Cut(address, "@")
	bundleInfo, isKnown := e.bundles[taggedAddress]
	if !isKnown {
		return nil, fmt.Errorf("%s: not found", address)
	}
	return bundleInfo, nil
}

func (e *fakeEngine) ListTags(_ context.Context, repository string) ([]string, error) {
	tags, isKnown := e.tags[repository]
	if !isKnown {
		return nil, fmt.Errorf("%s: this registry does not list its tags", repository)
	}
	return tags, nil
}

func (*fakeEngine) ListOrchestrators() []string {
	return []string{"compose", "kubernetes", "swarm"}
}

func (*fakeEngine) IsDockerTarget(target manifest.Target) bool {
	return target.Orchestrator == "compose" || target.Orchestrator == "swarm"
}

// session is an open editor, and the person who types.
type session struct {
	t      *testing.T
	engine *fakeEngine
	model  *model
	isOver bool
}

func openTestEditor(t *testing.T, nemoEngine *fakeEngine, stackManifest *manifest.Manifest, mode Mode) *session {
	t.Helper()
	options := Options{
		Mode:        mode,
		IsNameTaken: func(name string) bool { return name == "taken" },
	}
	session := &session{
		t:      t,
		engine: nemoEngine,
		model:  newModel(newDraft(t.Context(), nemoEngine, stackManifest, options)),
	}
	session.model.Update(tea.WindowSizeMsg{Width: 200, Height: 200})
	session.run(session.model.Init())
	return session
}

// run runs a command and gives its messages to the model, as bubbletea does.
func (s *session) run(command tea.Cmd) {
	s.t.Helper()
	if command == nil {
		return
	}
	switch message := command().(type) {
	case nil, spinner.TickMsg: // the spinner turns only for a person
	case tea.BatchMsg:
		for _, batchedCommand := range message {
			s.run(batchedCommand)
		}
	case tea.QuitMsg:
		s.isOver = true
	default:
		_, nextCommand := s.model.Update(message)
		s.run(nextCommand)
	}
}

var keysByName = map[string]tea.KeyPressMsg{
	"enter":     {Code: tea.KeyEnter},
	"esc":       {Code: tea.KeyEscape},
	"up":        {Code: tea.KeyUp},
	"down":      {Code: tea.KeyDown},
	"left":      {Code: tea.KeyLeft},
	"right":     {Code: tea.KeyRight},
	"space":     {Code: tea.KeySpace, Text: " "},
	"shift+tab": {Code: tea.KeyTab, Mod: tea.ModShift},
	"ctrl+c":    {Code: 'c', Mod: tea.ModCtrl},
	"ctrl+r":    {Code: 'r', Mod: tea.ModCtrl},
	"ctrl+u":    {Code: 'u', Mod: tea.ModCtrl},
}

func (s *session) press(keyNames ...string) {
	s.t.Helper()
	for _, keyName := range keyNames {
		key, isNamed := keysByName[keyName]
		if !isNamed {
			s.t.Fatalf("unknown key %s", keyName)
		}
		_, command := s.model.Update(key)
		s.run(command)
	}
}

func (s *session) typeText(text string) {
	s.t.Helper()
	for _, r := range text {
		_, command := s.model.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
		s.run(command)
	}
}

// answer types a text over the former one, and goes on.
func (s *session) answer(text string) {
	s.t.Helper()
	s.press("ctrl+u")
	s.typeText(text)
	s.press("enter")
}

// text returns what the terminal shows, without the styles.
func (s *session) text() string {
	return ansi.Strip(s.model.View().Content)
}

// lines returns the lines that the terminal shows, without the spaces at their end.
func (s *session) lines() []string {
	lines := strings.Split(s.text(), "\n")
	for i := range lines {
		lines[i] = strings.TrimRight(lines[i], " ")
	}
	return lines
}

func (s *session) expectText(expectedTexts ...string) {
	s.t.Helper()
	text := s.text()
	for _, expectedText := range expectedTexts {
		if !strings.Contains(text, expectedText) {
			s.t.Fatalf("expected %q on the terminal, got:\n%s", expectedText, text)
		}
	}
}

func (s *session) expectQuestion(kind questionKind, name string) {
	s.t.Helper()
	s.expectQuestionOf(question{kind: kind, name: name})
}

func (s *session) expectQuestionOf(expectedQuestion question) {
	s.t.Helper()
	if s.model.question != expectedQuestion {
		s.t.Fatalf("expected question %v, got %v:\n%s", expectedQuestion, s.model.question, s.text())
	}
}

// openLine opens the question of a line of the review.
func (s *session) openLine(kind questionKind, name string) {
	s.t.Helper()
	s.openLineOf(question{kind: kind, name: name})
}

func (s *session) openLineOf(expectedQuestion question) {
	s.t.Helper()
	s.moveToLine(expectedQuestion)
	s.press("enter")
	s.expectQuestionOf(expectedQuestion)
}

func (s *session) moveToLine(expectedQuestion question) {
	s.t.Helper()
	s.expectQuestion(questionReview, "")
	review := s.model.screen.(*reviewScreen)
	lines := s.model.draft.listReviewLines()
	index := slices.IndexFunc(lines, func(line reviewLine) bool { return line.question != nil && *line.question == expectedQuestion })
	if index < 0 {
		s.t.Fatalf("no line opens %v:\n%s", expectedQuestion, s.text())
	}
	s.moveTo(review, index)
}

// save goes to the last line of the review and presses enter.
func (s *session) save() {
	s.t.Helper()
	s.expectQuestion(questionReview, "")
	s.moveTo(s.model.screen.(*reviewScreen), len(s.model.draft.listReviewLines())-1)
	s.press("enter")
}

func (s *session) moveTo(review *reviewScreen, index int) {
	s.t.Helper()
	for range 2 * len(s.model.draft.listReviewLines()) {
		cursor := review.findCursor(s.model.draft.listReviewLines())
		if cursor == index {
			return
		}
		if cursor < index {
			s.press("down")
		} else {
			s.press("up")
		}
	}
	s.t.Fatalf("the cursor does not reach line %d:\n%s", index, s.text())
}

func (s *session) expectSaved() {
	s.t.Helper()
	if !s.isOver || !s.model.isSaved {
		s.t.Fatalf("expected the stack saved, got:\n%s", s.text())
	}
}

func decodeManifest(t *testing.T, manifestYAML string) *manifest.Manifest {
	t.Helper()
	stackManifest, err := manifest.Decode([]byte(manifestYAML), "/stacks")
	if err != nil {
		t.Fatal(err)
	}
	return stackManifest
}

func encodeManifest(t *testing.T, stackManifest *manifest.Manifest) string {
	t.Helper()
	data, err := stackManifest.Encode()
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func expectManifest(t *testing.T, stackManifest *manifest.Manifest, expectedYAML string) {
	t.Helper()
	expectedText := encodeManifest(t, decodeManifest(t, expectedYAML))
	if text := encodeManifest(t, stackManifest); text != expectedText {
		t.Errorf("expected:\n%s\ngot:\n%s", expectedText, text)
	}
}
