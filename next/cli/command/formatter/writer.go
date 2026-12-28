package formatter

import (
	"io"
	"slices"

	"github.com/charmbracelet/colorprofile"
	"github.com/moby/term"
)

// NewWriter returns a writer that keeps the styles that its terminal can show, and removes
// them if out is not a terminal. NO_COLOR and TERM are read in environment.
func NewWriter(out io.Writer, environment []string) io.Writer {
	profile := colorprofile.NoTTY
	if IsTerminal(out) {
		profile = colorprofile.Env(environment)
	}
	return &colorprofile.Writer{Forward: out, Profile: profile}
}

// Terminal is a stream that knows if it is a terminal, such as the one of a test.
type Terminal interface {
	IsTerminal() bool
}

// IsTerminal is true if a stream, a reader or a writer, is a terminal.
func IsTerminal(stream any) bool {
	if terminal, ok := stream.(Terminal); ok {
		return terminal.IsTerminal()
	}
	_, isTerminal := term.GetFdInfo(stream)
	return isTerminal
}

// GetTerminalSize returns the size of a terminal in characters. It is 0 if it is not known.
func GetTerminalSize(out io.Writer) (width, height int) {
	descriptor, isTerminal := term.GetFdInfo(out)
	if !isTerminal {
		return 0, 0
	}
	size, err := term.GetWinsize(descriptor)
	if err != nil {
		return 0, 0
	}
	return int(size.Width), int(size.Height)
}

// CanMoveCursor is true if nemo can write again over what it wrote, on a terminal with this
// environment. A terminal that TERM does not describe only takes lines.
func CanMoveCursor(environment []string) bool {
	return !slices.Contains(environment, "TERM=dumb") && colorprofile.Env(environment) > colorprofile.NoTTY
}
