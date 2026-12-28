package editor

import (
	"errors"
	"fmt"
	"strings"
	"unicode"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
)

// textField is a text on one line.
type textField struct {
	input textinput.Model
	// initialText is the text that the field was opened with. It is empty for a text of
	// several lines, which the input cannot show: the person can only replace it.
	initialText string
}

// newTextField returns a field with a text. The placeholder is shown if there is no text.
func newTextField(text, placeholder string) textField {
	input := textinput.New()
	input.Prompt = "> "
	input.Placeholder = removeControlCharacters(placeholder)
	styles := input.Styles()
	styles.Cursor.Blink = false
	input.SetStyles(styles)
	input.Focus()
	lineCount := countLines(text)
	if lineCount > 1 {
		input.Placeholder = fmt.Sprintf("a text of %d lines: type another one to replace it", lineCount)
		text = ""
	}
	input.SetValue(text)
	input.CursorEnd()
	// The input removes the control characters: what it holds is not always the text.
	return textField{input: input, initialText: input.Value()}
}

func (f *textField) Keys() string { return "" }

func (f *textField) HandleKey(key tea.KeyPressMsg) bool {
	if key.String() == "enter" {
		return true
	}
	f.input, _ = f.input.Update(key)
	return false
}

func (f *textField) HandlePaste(text string) error {
	text = strings.TrimRight(text, "\r\n")
	if strings.ContainsAny(text, "\r\n") {
		return errors.New("this text has several lines: write it to a file, and give the path of the file")
	}
	f.input, _ = f.input.Update(tea.PasteMsg{Content: text})
	return nil
}

func (f *textField) View(width int) ([]string, int) {
	return []string{" " + formatInput(f.input, width-1)}, 0
}

// formatInput returns an input in this width: it shows the part of the text around the
// cursor. In it, the characters that change the order of a text are
// replaced: a command of the manifest is shown as it runs.
func formatInput(input textinput.Model, width int) string {
	const promptAndCursorWidth = 4
	input.SetWidth(max(minWidth/2, width-promptAndCursorWidth))
	input.SetCursor(input.Position()) // the input then finds which part to show
	return strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Bidi_Control, r) {
			return unicode.ReplacementChar
		}
		return r
	}, input.View())
}

// text returns what the person typed, without the spaces around it.
func (f *textField) text() string {
	return strings.TrimSpace(f.input.Value())
}

func (f *textField) isChanged() bool {
	return f.input.Value() != f.initialText
}
