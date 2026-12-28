package editor

import (
	"slices"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sntns/nemo/next/cli/command/formatter"
)

// choiceField is a list where the person chooses one line.
type choiceField struct {
	options []option
	cursor  int
}

// option is a line of a list.
type option struct {
	value string
	label string
	// help tells what the option does.
	help string
}

// newChoiceField returns a list with the cursor on a value, or on the first line if the list
// does not have it.
func newChoiceField(options []option, value string) choiceField {
	cursor := slices.IndexFunc(options, func(option option) bool { return option.value == value })
	return choiceField{options: options, cursor: max(0, cursor)}
}

func (f *choiceField) Keys() string { return "↑/↓ choose" }

func (f *choiceField) HandleKey(key tea.KeyPressMsg) bool {
	switch key.String() {
	case "up", "k":
		f.cursor = max(0, f.cursor-1)
	case "down", "j":
		f.cursor = max(0, min(len(f.options)-1, f.cursor+1))
	case "enter":
		return true
	}
	return false
}

func (f *choiceField) HandlePaste(string) error { return nil }

func (f *choiceField) View(int) ([]string, int) {
	labelWidth := 0
	for _, option := range f.options {
		labelWidth = max(labelWidth, ansi.StringWidth(option.label))
	}
	var lines []string
	for i, option := range f.options {
		line := padRight(removeControlCharacters(option.label), labelWidth)
		if option.help != "" {
			line += "   " + formatter.Faint.Render(removeControlCharacters(option.help))
		}
		lines = append(lines, formatCursor(i == f.cursor)+line)
	}
	return lines, f.cursor
}

// selectedValue returns the value of the line of the cursor.
func (f *choiceField) selectedValue() string {
	if f.cursor >= len(f.options) {
		return ""
	}
	return f.options[f.cursor].value
}
