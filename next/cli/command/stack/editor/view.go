package editor

import (
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sntns/nemo/next/cli/command/formatter"
)

// minWidth is the width that the texts need on the smallest terminal.
const minWidth = 20

// readingMark is replaced with the spinner of the model in the lines of the screens.
const readingMark = "⣿"

// formatReading returns a line about what nemo reads.
func formatReading(what string) string {
	return " " + readingMark + " Reading " + removeControlCharacters(what)
}

// View draws the question. If the lines of the screen are too many for the terminal, it shows
// those around the cursor.
func (m *model) View() tea.View {
	header := m.wrap(m.formatSteps()) + "\n\n"
	header += m.wrap(formatter.Bold.Render(removeControlCharacters(m.screen.Title()))) + "\n"
	if description := m.screen.Description(); description != "" {
		header += m.formatDescription(description) + "\n"
	}

	footer := "\n"
	if m.problem != "" {
		footer += m.wrap(formatter.Red.Render("! "+removeControlCharacters(m.problem))) + "\n\n"
	}
	footer += m.wrap(formatter.Faint.Render(m.formatKeys()))

	lines, cursorLine := m.screen.View(max(minWidth, m.width))
	for i, line := range lines {
		line = strings.ReplaceAll(line, readingMark, m.spinner.View())
		lines[i] = ansi.Truncate(line, max(minWidth, m.width), "…")
	}
	headerHeight := strings.Count(header, "\n") + 1
	footerHeight := strings.Count(footer, "\n") + 1
	lines = selectVisibleLines(lines, cursorLine, m.height-headerHeight-footerHeight)

	view := tea.NewView(header + "\n" + strings.Join(lines, "\n") + "\n" + footer)
	view.AltScreen = true
	view.MouseMode = tea.MouseModeCellMotion
	return view
}

// formatDescription returns the first lines of a description. A bundle may have a long one,
// which must not push the question out of the terminal.
func (m *model) formatDescription(description string) string {
	text := m.wrap(formatter.Faint.Render(removeControlCharacters(description)))
	lines := strings.Split(text, "\n")
	maxLines := max(2, m.height/3)
	if len(lines) <= maxLines {
		return text
	}
	lines = lines[:maxLines]
	lines = append(lines, formatter.Faint.Render(" …"))
	return strings.Join(lines, "\n")
}

// wrap cuts a text in lines that the terminal can show.
func (m *model) wrap(text string) string {
	return lipgloss.NewStyle().Width(max(minWidth, m.width-1)).PaddingLeft(1).Render(text)
}

// formatSteps returns the steps, with what is done and what needs an answer.
func (m *model) formatSteps() string {
	incompleteSteps := m.draft.listIncompleteSteps()
	questions := m.draft.listQuestions()
	currentStep := m.question.step()

	var stepNames []string
	var formattedSteps []string
	for _, question := range questions {
		stepName := string(question.step())
		if slices.Contains(stepNames, stepName) {
			continue
		}
		stepNames = append(stepNames, stepName)
		switch {
		case question.step() == currentStep:
			formattedSteps = append(formattedSteps, formatter.Cyan.Render("● "+stepName+m.formatPosition(questions)))
		case question.step() == stepReview || !m.hasSeenReview && !m.visitedSteps[question.step()]:
			formattedSteps = append(formattedSteps, formatter.Faint.Render("○ "+stepName))
		case incompleteSteps[question.step()]:
			formattedSteps = append(formattedSteps, formatter.Red.Render("!")+" "+stepName)
		default:
			formattedSteps = append(formattedSteps, formatter.Green.Render("✓")+" "+stepName)
		}
	}
	return strings.Join(formattedSteps, formatter.Faint.Render("  ›  "))
}

// formatPosition returns where the parameter or the credential is among the others, such as
// " 2/5".
func (m *model) formatPosition(questions []question) string {
	isInput := m.question.kind == questionParameter || m.question.kind == questionCredential
	if !isInput || m.question.installation != "" {
		return ""
	}
	var questionsOfKind []question
	for _, question := range questions {
		if question.kind == m.question.kind {
			questionsOfKind = append(questionsOfKind, question)
		}
	}
	return fmt.Sprintf(" %d/%d", slices.Index(questionsOfKind, m.question)+1, len(questionsOfKind))
}

func (m *model) formatKeys() string {
	if m.isAskingToQuit {
		return "Quit without saving? y quits, any other key stays"
	}
	var keys []string
	if screenKeys := m.screen.Keys(); screenKeys != "" {
		keys = append(keys, screenKeys)
	}
	if m.question.kind == questionReview {
		keys = append(keys, "enter opens the line, or saves on the last one", "esc quit")
		return strings.Join(keys, " · ")
	}
	keys = append(keys, "enter next", "shift+tab back", "ctrl+r review", "esc quit")
	return strings.Join(keys, " · ")
}

// selectVisibleLines returns the lines around the one of the cursor that fit in a height,
// and tells how many it leaves out.
func selectVisibleLines(lines []string, cursorLine, height int) []string {
	if len(lines) <= height {
		return lines
	}
	height = max(3, height)
	above := func(count int) string { return formatter.Faint.Render(fmt.Sprintf("   ↑ %d more", count)) }
	below := func(count int) string { return formatter.Faint.Render(fmt.Sprintf("   ↓ %d more", count)) }

	// At the start and at the end, one line tells what is left out, and not two.
	first := cursorLine - (height-2)/2
	if first <= 1 {
		last := height - 1
		return append(slices.Clone(lines[:last]), below(len(lines)-last))
	}
	last := first + height - 2
	if last >= len(lines)-1 {
		first = len(lines) - (height - 1)
		return append([]string{above(first)}, lines[first:]...)
	}
	visibleLines := append([]string{above(first)}, lines[first:last]...)
	return append(visibleLines, below(len(lines)-last))
}
