package editor

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sntns/nemo/next/cli/command/formatter"
)

// reviewScreen shows the whole stack. The model opens the question of the line of the
// cursor, or saves the stack.
type reviewScreen struct {
	draft *draft
	// selectedLine is the line of the cursor. It is a line and not an index, because the
	// lines above it change while the bundles are read.
	selectedLine reviewLine
	hasMoved     bool
}

func newReviewScreen(d *draft) *reviewScreen {
	return &reviewScreen{draft: d}
}

func (s *reviewScreen) Title() string { return "Review" }

func (s *reviewScreen) Description() string { return "" }

func (s *reviewScreen) Keys() string { return "↑/↓ move" }

func (s *reviewScreen) HandleKey(key tea.KeyPressMsg) bool {
	lines := s.draft.listReviewLines()
	cursor := s.findCursor(lines)
	direction := 0
	switch key.String() {
	case "up", "k":
		direction = -1
	case "down", "j":
		direction = 1
	case "enter":
		s.selectedLine = lines[cursor]
		return true
	default:
		return false
	}

	// The cursor stops only on a line that does something, and once on an input that is
	// repeated.
	for i := cursor + direction; i >= 0 && i < len(lines); i += direction {
		canStop := lines[i].question != nil || lines[i].isSave
		if canStop && !isSameLine(lines[i], lines[cursor]) {
			s.selectedLine = lines[i]
			s.hasMoved = true
			return false
		}
	}
	return false
}

func (s *reviewScreen) HandlePaste(string) error { return nil }

// findCursor returns the line that the person moved to, or else the first one that needs an
// answer, or else the last one, which saves.
func (s *reviewScreen) findCursor(lines []reviewLine) int {
	for i, line := range lines {
		if s.hasMoved && isSameLine(line, s.selectedLine) {
			return i
		}
	}
	for i, line := range lines {
		if !s.hasMoved && line.isIncomplete && line.question != nil {
			return i
		}
	}
	return len(lines) - 1
}

func isSameLine(a, b reviewLine) bool {
	if a.question == nil || b.question == nil {
		return a.question == nil && b.question == nil && a.isSave && b.isSave
	}
	return *a.question == *b.question
}

func (s *reviewScreen) View(width int) ([]string, int) {
	lines := s.draft.listReviewLines()
	cursor := s.findCursor(lines)

	labelWidths := map[int]int{}
	for _, line := range lines {
		if line.value != "" {
			labelWidths[line.indent] = max(labelWidths[line.indent], len([]rune(line.label)))
		}
	}

	var texts []string
	cursorLine := 0
	for i, line := range lines {
		if line.isSave {
			texts = append(texts, "")
		}
		if i == cursor {
			cursorLine = len(texts)
		}
		if line.isError {
			text := formatter.Red.Render(removeControlCharacters(line.label))
			errorIndent := cursorWidth + 2 + 2*line.indent
			for errorLine := range strings.SplitSeq(ansi.Wrap(text, max(minWidth, width-errorIndent), ""), "\n") {
				texts = append(texts, padRight("", errorIndent)+errorLine)
			}
			continue
		}
		texts = append(texts, formatCursor(i == cursor)+formatReviewLine(line, labelWidths[line.indent], width-cursorWidth))
	}
	return texts, cursorLine
}

// formatReviewLine returns a line that may be longer than width, which the model cuts. If the
// line has an installation, its value is cut instead, so that the installation stays.
func formatReviewLine(line reviewLine, labelWidth, width int) string {
	mark := "  "
	if line.isIncomplete {
		mark = formatter.Red.Render("!") + " "
	}
	label := removeControlCharacters(line.label)
	if line.value != "" {
		label = padRight(label, labelWidth)
	}
	if line.indent == 0 {
		label = formatter.Bold.Render(label)
	}
	start := mark + padRight("", 2*line.indent) + label + "  "
	value := removeControlCharacters(line.value)
	end := ""
	if line.installation != "" {
		end = "  (" + removeControlCharacters(line.installation) + ")"
		value = ansi.Truncate(value, max(minWidth, width-ansi.StringWidth(start+end)), "…")
	}
	if line.isIncomplete {
		value = formatter.Red.Render(value)
	}
	return start + value + formatter.Faint.Render(end)
}

// Save has nothing to write: each question wrote its answer.
func (s *reviewScreen) Save() error { return nil }
