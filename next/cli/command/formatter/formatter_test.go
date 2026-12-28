package formatter_test

import (
	"bytes"
	"io"
	"slices"
	"testing"

	"github.com/sntns/nemo/next/cli/command/formatter"
)

func TestAlignColumns(t *testing.T) {
	lines := formatter.AlignColumns([][]string{
		{"NAME", "STATE", "MESSAGE"},
		{"api", formatter.Green.Render("Ready"), ""},
		{"测试-database", "", "late"},
		{"web"},
	})
	expectedLines := []string{
		"NAME           STATE  MESSAGE",
		"api            " + formatter.Green.Render("Ready"),
		"测试-database         late",
		"web",
	}
	if !slices.Equal(lines, expectedLines) {
		t.Errorf("expected %q, got %q", expectedLines, lines)
	}
}

// A file or a pipe never gets the styles, even if the variables of the terminal are set.
func TestWriterWithoutTerminal(t *testing.T) {
	var out bytes.Buffer
	writer := formatter.NewWriter(&out, []string{"TERM=xterm-256color", "COLORTERM=truecolor"})
	if _, err := io.WriteString(writer, formatter.Red.Render("error:")+" no space left\n"); err != nil {
		t.Fatal(err)
	}
	if out.String() != "error: no space left\n" {
		t.Errorf("expected the text without its styles, got %q", out.String())
	}
	if formatter.IsTerminal(&out) {
		t.Error("expected a buffer not to be a terminal")
	}
}

func TestCanMoveCursor(t *testing.T) {
	tests := []struct {
		name        string
		environment []string
		expected    bool
	}{
		{name: "terminal", environment: []string{"TERM=xterm-256color"}, expected: true},
		{name: "without colors", environment: []string{"TERM=xterm-256color", "NO_COLOR=1"}, expected: true},
		{name: "dumb", environment: []string{"TERM=dumb"}},
		{name: "dumb with colors", environment: []string{"TERM=dumb", "CLICOLOR_FORCE=1"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if canMoveCursor := formatter.CanMoveCursor(tc.environment); canMoveCursor != tc.expected {
				t.Errorf("expected %v, got %v", tc.expected, canMoveCursor)
			}
		})
	}
}
