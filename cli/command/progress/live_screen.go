package progress

import (
	"io"
	"slices"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// liveScreen writes frames over one another. It relies on formatFrame: a line takes one line
// of the terminal, so that the cursor can move back over the former frame.
type liveScreen struct {
	out           io.Writer
	previousLines []string
	previousWidth int
}

// paint replaces the former frame. A frame is written at once, and shows the cursor again at
// its end, so that a nemo that is killed does not leave the terminal without a cursor.
func (s *liveScreen) paint(lines []string, width, height int) {
	if width < s.previousWidth || len(s.previousLines) >= height {
		// The terminal is smaller: it has wrapped the lines of the former frame, or some are
		// out of reach. Leave them, and start again below.
		s.previousLines = nil
	}
	if width == s.previousWidth && slices.Equal(lines, s.previousLines) {
		return
	}

	var frame strings.Builder
	frame.WriteString(ansi.HideCursor)
	if len(s.previousLines) > 0 {
		frame.WriteString(ansi.CursorUp(len(s.previousLines)))
	}
	frame.WriteString("\r" + ansi.EraseScreenBelow)
	for _, line := range lines {
		frame.WriteString(line + "\n")
	}
	frame.WriteString(ansi.ShowCursor)
	_, _ = io.WriteString(s.out, frame.String()) //nolint:errcheck // a terminal that is gone does not stop the command

	s.previousLines = lines
	s.previousWidth = width
}

// release leaves the last frame on the terminal: the next one starts below.
func (s *liveScreen) release() {
	s.previousLines = nil
}
