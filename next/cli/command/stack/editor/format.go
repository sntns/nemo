package editor

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/charmbracelet/x/ansi"
	"github.com/cnabio/cnab-go/secrets/host"

	"github.com/sntns/nemo/next/cli/command/formatter"
	"github.com/sntns/nemo/next/pkg/manifest"
)

// hiddenValue is shown instead of a secret.
const hiddenValue = "••••••••"

// cursorWidth is the width of what formatCursor returns.
const cursorWidth = 3

func formatCursor(isSelected bool) string {
	if isSelected {
		return " " + formatter.Cyan.Render(">") + " "
	}
	return "   "
}

// removeControlCharacters makes a text of a manifest or of a bundle safe to show on one line:
// it may have escape sequences, or characters that change the order of the text.
func removeControlCharacters(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		if unicode.Is(unicode.Bidi_Control, r) {
			return unicode.ReplacementChar
		}
		return r
	}, text)
}

func padRight(text string, width int) string {
	return text + strings.Repeat(" ", max(0, width-ansi.StringWidth(text)))
}

// formatSource returns the kind of a source and its text, or hides it if it is the value
// itself.
func formatSource(source manifest.Source) string {
	if strings.EqualFold(source.Key, host.SourceValue) {
		return hiddenValue
	}
	return source.Key + " " + source.Value
}

// formatParameterValue returns the value that the manifest gives a parameter. The value is
// hidden unless a bundle says that it is no secret.
func formatParameterValue(value manifest.Value, isSecret bool) string {
	if value.Source != nil {
		return formatSource(*value.Source)
	}
	if isSecret {
		return hiddenValue
	}
	lineCount := countLines(value.Literal)
	if lineCount > 1 {
		return fmt.Sprintf("a text of %d lines", lineCount)
	}
	if value.Literal == "" {
		return "an empty text"
	}
	return value.Literal
}

func countLines(text string) int {
	return strings.Count(strings.TrimRight(text, "\r\n"), "\n") + 1
}

// formatValue returns a value of a JSON schema as a person writes it in a manifest.
func formatValue(value any) string {
	if text, isText := value.(string); isText {
		return text
	}
	data, err := json.Marshal(value)
	if err != nil {
		return fmt.Sprint(value)
	}
	return string(data)
}

// maxShownLength is how much of a text of a bundle is shown.
const maxShownLength = 200

// shortenText returns the start of a text that is too long to be read here.
func shortenText(text string) string {
	runes := []rune(text)
	if len(runes) <= maxShownLength {
		return text
	}
	return string(runes[:maxShownLength]) + "…"
}

// makeTypedPathAbsolute returns the absolute path of a file that the person typed. The
// manifest is saved, then read from another folder. A path that starts with a variable, such
// as $HOME/token, stays as it is: the variable is replaced when the file is read.
func makeTypedPathAbsolute(path string) string {
	withoutHome, startsWithHome := strings.CutPrefix(filepath.ToSlash(path), "~/")
	if startsWithHome {
		userHome, err := os.UserHomeDir()
		if err == nil {
			return filepath.Join(userHome, withoutHome)
		}
	}
	if manifest.IsAbsolutePath(os.ExpandEnv(path)) {
		return path
	}
	return filepath.Join(getWorkingDirectory(), path)
}

// newTypedSource returns the source that the person gave.
func newTypedSource(key, text string) manifest.Source {
	if strings.EqualFold(key, host.SourcePath) {
		text = makeTypedPathAbsolute(text)
	}
	return manifest.Source{Key: key, Value: text}
}

// formatInputTitle returns the title of the question on a parameter or on a credential.
func formatInputTitle(kind, inputName, installationName string) string {
	if installationName == "" {
		return kind + " " + inputName
	}
	return kind + " " + inputName + " of " + installationName
}

// formatUndeclaredInput tells what to do with an input that nemo up refuses.
func formatUndeclaredInput(installationName string) string {
	if installationName == "" {
		return "No bundle declares it, so nemo up refuses it. Choose none to remove it."
	}
	return "Its bundle does not declare it, so nemo up refuses it. Choose none to remove it."
}
