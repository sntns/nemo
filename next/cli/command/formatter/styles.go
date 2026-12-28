// Package formatter has how the commands of nemo color and align their text.
package formatter

import "charm.land/lipgloss/v2"

// The styles of the text of the commands. A writer that is not a terminal gets the text
// without them: see NewWriter.
var (
	Bold   = lipgloss.NewStyle().Bold(true)
	Faint  = lipgloss.NewStyle().Faint(true)
	Green  = lipgloss.NewStyle().Foreground(lipgloss.Green)
	Yellow = lipgloss.NewStyle().Foreground(lipgloss.Yellow)
	Red    = lipgloss.NewStyle().Foreground(lipgloss.Red)
	Cyan   = lipgloss.NewStyle().Foreground(lipgloss.Cyan)
)
