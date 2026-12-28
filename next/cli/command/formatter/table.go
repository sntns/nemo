package formatter

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// columnGap is the space between two columns.
const columnGap = "  "

// AlignColumns returns one line for each row, with its cells aligned. The styles of a cell
// do not count in its width.
func AlignColumns(rows [][]string) []string {
	columnWidths := []int{}
	for _, row := range rows {
		for column, cell := range row {
			if column == len(columnWidths) {
				columnWidths = append(columnWidths, 0)
			}
			columnWidths[column] = max(columnWidths[column], ansi.StringWidth(cell))
		}
	}

	lines := []string{}
	for _, row := range rows {
		line := ""
		padding := "" // it is only written before a cell that has something
		for column, cell := range row {
			cellWidth := ansi.StringWidth(cell)
			if cellWidth > 0 {
				line += padding + cell
				padding = ""
			}
			padding += strings.Repeat(" ", columnWidths[column]-cellWidth) + columnGap
		}
		lines = append(lines, line)
	}
	return lines
}
