package editor

import (
	"errors"
	"slices"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/cnabio/cnab-go/secrets/host"

	"github.com/sntns/nemo/next/cli/command/formatter"
	"github.com/sntns/nemo/next/pkg/manifest"
)

// sourceField is a text, and what this text is: the path of a file, the name of a variable,
// the value itself... The person chooses the kind on the first line, and types the text on
// the second.
type sourceField struct {
	label string
	kinds []sourceKind
	// kindIndex is the chosen kind.
	kindIndex        int
	initialKindIndex int
	// texts has the text of each kind, so that a secret typed for one is never shown as the
	// text of another.
	texts        []textField
	isTypingText bool
}

// sourceKind is a kind of text.
type sourceKind struct {
	key string
	// textLabel tells what the text is. It is empty if this kind has no text.
	textLabel   string
	placeholder string
	isHidden    bool
}

// noneKey is the kind of a value that the manifest does not give. The person chooses it to
// remove the value.
const noneKey = "none"

// literalKey is the kind of a value that the manifest gives as a text, and not as a source.
const literalKey = "text"

// secretSourceKinds returns the kinds of the source of a secret. usedKey is the kind that the
// manifest has: it is added if it is another one, for a front end with its own secrets.
func secretSourceKinds(usedKey string) []sourceKind {
	sourceKinds := []sourceKind{
		{key: host.SourcePath, textLabel: "File", placeholder: "/run/secrets/token"},
		{key: host.SourceEnv, textLabel: "Variable", placeholder: "TOKEN"},
		{key: host.SourceCommand, textLabel: "Command", placeholder: "pass show token"},
		{key: host.SourceValue, textLabel: "Value", isHidden: true},
	}
	isListed := slices.ContainsFunc(sourceKinds, func(kind sourceKind) bool { return strings.EqualFold(kind.key, usedKey) })
	if usedKey != "" && !isListed {
		sourceKinds = append(sourceKinds, sourceKind{key: usedKey, textLabel: "Text"})
	}
	return sourceKinds
}

// newSourceField returns a field with this kind and this text. If the kind is empty, it is
// the first one.
func newSourceField(label string, kinds []sourceKind, key, text string) sourceField {
	field := sourceField{label: label, kinds: kinds}
	for i, kind := range kinds {
		kindText := ""
		if strings.EqualFold(kind.key, key) {
			field.kindIndex = i
			kindText = text
		}
		textField := newTextField(kindText, kind.placeholder)
		if kind.isHidden {
			textField.input.EchoMode = textinput.EchoPassword
		}
		field.texts = append(field.texts, textField)
	}
	field.initialKindIndex = field.kindIndex
	field.isTypingText = key != "" && field.kind().textLabel != ""
	return field
}

func (f *sourceField) Keys() string {
	if f.kind().textLabel == "" {
		return "←/→ kind"
	}
	return "↑/↓ kind or text · ←/→ kind"
}

func (f *sourceField) HandleKey(key tea.KeyPressMsg) bool {
	hasText := f.kind().textLabel != ""
	switch key.String() {
	case "up":
		f.isTypingText = false
		return false
	case "down":
		f.isTypingText = hasText
		return false
	case "enter":
		if hasText && !f.isTypingText {
			f.isTypingText = true
			return false
		}
		return true
	}
	if f.isTypingText {
		return f.texts[f.kindIndex].HandleKey(key)
	}
	switch key.String() {
	case "left":
		f.kindIndex = (f.kindIndex + len(f.kinds) - 1) % len(f.kinds)
	case "right":
		f.kindIndex = (f.kindIndex + 1) % len(f.kinds)
	}
	return false
}

func (f *sourceField) HandlePaste(text string) error {
	if f.kind().textLabel == "" {
		return nil
	}
	if !f.isTypingText {
		return errors.New("choose first what the text is, then press enter")
	}
	return f.texts[f.kindIndex].HandlePaste(text)
}

func (f *sourceField) View(width int) ([]string, int) {
	textLabelWidth := len(f.label)
	for _, kind := range f.kinds {
		textLabelWidth = max(textLabelWidth, len(kind.textLabel))
	}

	inputColumn := cursorWidth + textLabelWidth + 2

	var kindTexts []string
	for i, kind := range f.kinds {
		kindName := removeControlCharacters(kind.key)
		if i == f.kindIndex {
			kindTexts = append(kindTexts, formatter.Cyan.Render("["+kindName+"]"))
		} else {
			kindTexts = append(kindTexts, formatter.Faint.Render(" "+kindName+" "))
		}
	}
	lines := []string{formatCursor(!f.isTypingText) + padRight(f.label, textLabelWidth) + "  " + strings.Join(kindTexts, " ")}
	if f.kind().textLabel == "" {
		return lines, 0
	}

	textInput := f.texts[f.kindIndex].input
	if !f.isTypingText {
		textInput.Blur()
	}
	lines = append(lines, formatCursor(f.isTypingText)+padRight(f.kind().textLabel, textLabelWidth)+"  "+formatInput(textInput, width-inputColumn))
	if f.isTypingText {
		return lines, 1
	}
	return lines, 0
}

// formatAnswer returns the source for the review, or a default if there is none.
func (f *sourceField) formatAnswer(defaultAnswer string) string {
	if f.text() == "" {
		return defaultAnswer
	}
	return formatSource(manifest.Source{Key: f.kind().key, Value: f.text()})
}

func (f *sourceField) kind() sourceKind {
	return f.kinds[f.kindIndex]
}

// text returns what the person typed. The spaces around it are kept only if it is hidden: a
// password may have some.
func (f *sourceField) text() string {
	if f.kind().isHidden {
		return f.texts[f.kindIndex].input.Value()
	}
	return f.texts[f.kindIndex].text()
}

// checkText refuses a kind without its text. Without a value before, it is only a person who
// looked at the kinds.
func (f *sourceField) checkText(wasGiven bool) error {
	isKindChanged := f.kindIndex != f.initialKindIndex
	if wasGiven && isKindChanged && f.kind().key != noneKey && f.text() == "" {
		return errors.New("the text is empty: choose none to remove the value")
	}
	return nil
}

func (f *sourceField) isChanged() bool {
	return f.kindIndex != f.initialKindIndex || f.texts[f.kindIndex].isChanged()
}
