package progress

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/sntns/nemo/next/cli/command/formatter"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/plan"
)

const (
	// refreshInterval is the time between two frames.
	refreshInterval = 100 * time.Millisecond
	// meterWidth is the largest number of squares of a meter.
	meterWidth = 10
	// detailIndent is the start of the lines that belong to a row.
	detailIndent = "    "
)

var spinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

// formatFrame returns the lines of the screen while the command runs. None is wider than the
// terminal, and they are fewer than its height: the screen can then move the cursor back
// over them. Without enough height, the rows that are done or that wait are left out: the
// title counts them.
func (c *liveCommand) formatFrame(width, height int, now time.Time) []string {
	lines := c.formatLines(c.rows, width, now)
	if len(lines) >= height {
		activeRows := []*liveRow{}
		for _, row := range c.rows {
			if row.status == event.Working || row.status == event.Failed || len(row.messages) > 0 {
				activeRows = append(activeRows, row)
			}
		}
		lines = c.formatLines(activeRows, width, now)
	}
	if len(lines) >= height {
		lines = lines[:max(height-1, 1)]
	}
	for index, line := range lines {
		lines[index] = ansi.Truncate(line, width-1, "…")
	}
	return lines
}

// formatResult returns the lines that stay on the terminal once the command has ended. They
// are complete. A command that has no plan and no message leaves nothing.
func (c *liveCommand) formatResult(width int) []string {
	if len(c.rows) == 0 && len(c.messages) == 0 {
		return nil
	}
	return c.formatLines(c.rows, width, c.endedAt)
}

func (c *liveCommand) formatLines(rows []*liveRow, width int, now time.Time) []string {
	workingInstallations := 0
	for _, row := range rows {
		if row.status == event.Working && row.serviceCount > 0 {
			workingInstallations++
		}
	}

	// The cells of the rows and of the services are aligned over the whole screen.
	rowCells := [][]string{}
	serviceCells := [][]string{}
	serviceCounts := []int{}
	for _, row := range rows {
		rowCells = append(rowCells, c.formatRow(row, now))
		serviceCount := 0
		for _, service := range row.services {
			// The services of an installation are shown if it is the only one at work, or
			// if it failed. Otherwise, only those that need attention are, unless the user
			// asks for all.
			isShown := service.needsAttention(now) ||
				row.status == event.Failed ||
				row.status == event.Working && (c.showAllServices || workingInstallations == 1)
			if isShown {
				serviceCells = append(serviceCells, formatService(service))
				serviceCount++
			}
		}
		serviceCounts = append(serviceCounts, serviceCount)
	}
	rowLines := formatter.AlignColumns(rowCells)
	serviceLines := formatter.AlignColumns(serviceCells)

	lines := []string{c.formatTitle(now)}
	if waitingStep := c.findWaitingStep(); waitingStep != nil {
		lines = append(lines, formatDetail(waitingStep.Text, width, formatter.Yellow)...)
	}
	for _, message := range c.messages {
		lines = append(lines, formatMessage(message, width)...)
	}
	for index, row := range rows {
		lines = append(lines, rowLines[index])
		if row.cause != "" && row.status != event.Unchanged {
			lines = append(lines, formatDetail(row.cause, width, formatter.Faint)...)
		}
		for _, message := range row.messages {
			lines = append(lines, formatMessage(message, width)...)
		}
		for _, serviceLine := range serviceLines[:serviceCounts[index]] {
			lines = append(lines, detailIndent+serviceLine)
		}
		serviceLines = serviceLines[serviceCounts[index]:]
		for _, failure := range row.failures {
			if failure != "" && !row.isExplainedByService(failure) {
				lines = append(lines, formatDetail(failure, width, formatter.Red)...)
			}
		}
		for _, logLine := range row.logLines {
			lines = append(lines, formatDetail("| "+logLine, width, formatter.Faint)...)
		}
	}
	return lines
}

// formatTitle returns a line such as "shop · up · 2/5 done · 1 working · 12s". Before the
// plan, it has what the command does.
func (c *liveCommand) formatTitle(now time.Time) string {
	title := formatter.Bold.Render(strings.TrimPrefix(c.stack+" · "+c.operation, " · "))
	details := []string{}
	if c.endedAt.IsZero() && c.isConnecting() {
		details = append(details, "connecting to the target") // without a spinner: it does not move
	} else if c.endedAt.IsZero() && c.findWaitingStep() != nil {
		details = append(details, formatter.Cyan.Render(formatSpinner(c.startedAt, now))+" waiting")
	} else if c.endedAt.IsZero() && len(c.steps) > 0 {
		lastStep := c.steps[len(c.steps)-1]
		details = append(details, formatter.Cyan.Render(formatSpinner(c.startedAt, now))+" "+formatOnOneLine(formatRunningStep(withImageNames(c.imageNames, lastStep), 0)))
	} else if len(c.rows) > 0 {
		details = append(details, c.formatCounts()...)
	}
	if duration := formatElapsed(now.Sub(c.startedAt)); duration != "" {
		details = append(details, duration)
	}
	for _, detail := range details {
		title += formatter.Faint.Render(" · ") + detail
	}
	return title
}

// isConnecting is true while the command connects to its target. ssh may then ask for a
// password on the same terminal.
func (c *liveCommand) isConnecting() bool {
	return slices.ContainsFunc(c.steps, func(step event.Event) bool {
		return step.Action == event.ActionConnect
	})
}

// findWaitingStep returns what the command waits for, such as the lock of the stack, or nil.
// Its text says who has the lock: it needs more than the title.
func (c *liveCommand) findWaitingStep() *event.Event {
	for _, step := range c.steps {
		if step.Action == event.ActionWait {
			return &step
		}
	}
	return nil
}

// formatCounts returns how many rows are done, at work, failed and waiting.
func (c *liveCommand) formatCounts() []string {
	doneCount, workingCount, failedCount, waitingCount := 0, 0, 0, 0
	for _, row := range c.rows {
		switch row.status {
		case event.Done, event.Unchanged:
			doneCount++
		case event.Working:
			workingCount++
		case event.Failed:
			failedCount++
		case event.Canceled, event.NotRun, "":
			waitingCount++
		}
	}
	counts := []string{fmt.Sprintf("%d/%d done", doneCount, len(c.rows))}
	if workingCount > 0 {
		counts = append(counts, fmt.Sprintf("%d working", workingCount))
	}
	if failedCount > 0 {
		counts = append(counts, formatter.Red.Render(fmt.Sprintf("%d failed", failedCount)))
	}
	if waitingCount > 0 && c.endedAt.IsZero() {
		counts = append(counts, fmt.Sprintf("%d waiting", waitingCount))
	}
	if waitingCount > 0 && !c.endedAt.IsZero() {
		counts = append(counts, fmt.Sprintf("%d not done", waitingCount))
	}
	return counts
}

// formatRow returns the cells of a row: its name, its action, how far it is and its
// duration.
func (c *liveCommand) formatRow(row *liveRow, now time.Time) []string {
	name := formatNodeName(row.nodeID)
	presentVerb, pastVerb := string(row.action), string(row.action)+" done"
	if verb, isKnown := actionVerbs[row.action]; isKnown {
		presentVerb, pastVerb = verb.present, verb.past
	}

	if row.status == event.Working && !c.endedAt.IsZero() {
		return []string{
			formatter.Yellow.Render("!") + " " + name,
			formatter.Yellow.Render(string(row.action) + " not finished"),
		}
	}
	switch row.status {
	case event.Working:
		return []string{
			formatter.Cyan.Render(formatSpinner(row.startedAt, now)) + " " + formatter.Bold.Render(name),
			presentVerb,
			c.formatProgress(row),
			formatter.Faint.Render(formatElapsed(now.Sub(row.startedAt))),
		}
	case event.Done:
		return []string{
			formatter.Green.Render("✔") + " " + name,
			formatter.Faint.Render(pastVerb),
			formatter.Faint.Render(row.formatContent()),
			formatter.Faint.Render(formatElapsed(row.endedAt.Sub(row.startedAt))),
		}
	case event.Unchanged:
		return []string{
			formatter.Green.Render("✔") + " " + name,
			formatter.Faint.Render("unchanged"),
			formatter.Faint.Render(row.formatContent()),
		}
	case event.Failed:
		return []string{
			formatter.Red.Render("✖") + " " + formatter.Bold.Render(name),
			formatter.Red.Render(string(row.action) + " failed"),
			"",
			formatter.Faint.Render(formatElapsed(row.endedAt.Sub(row.startedAt))),
		}
	case event.Canceled:
		return []string{
			formatter.Yellow.Render("!") + " " + name,
			formatter.Yellow.Render(string(row.action) + " canceled"),
		}
	case event.NotRun:
		return []string{
			formatter.Faint.Render("· " + name),
			formatter.Faint.Render("not started"),
			formatter.Faint.Render(row.notRunReason),
		}
	}
	if !c.endedAt.IsZero() {
		return []string{
			formatter.Faint.Render("· " + name),
			formatter.Faint.Render("not started"),
		}
	}
	return []string{
		formatter.Faint.Render("· " + name),
		formatter.Faint.Render(string(row.action)),
		formatter.Faint.Render("waiting"),
	}
}

// formatProgress returns how far a row at work is.
func (c *liveCommand) formatProgress(row *liveRow) string {
	if row.nodeID == imagesRowID {
		return fmt.Sprintf("%d/%d", row.images.done+row.images.kept, row.images.planned)
	}
	if len(row.steps) > 0 {
		lastStep := row.steps[len(row.steps)-1]
		return formatOnOneLine(formatRunningStep(withImageNames(c.imageNames, lastStep), 0))
	}
	if len(row.services) == 0 && row.serviceCount == 0 {
		return ""
	}
	serviceCount := max(row.serviceCount, len(row.services))
	suffix := "services ready"
	if row.action == "uninstall" {
		suffix = "services removed"
	}
	return fmt.Sprintf("%s %d/%d %s", row.formatMeter(serviceCount), row.countReadyServices(), serviceCount, suffix)
}

// formatMeter returns a square for each service: green if it is ready, red if it failed,
// yellow if it starts, empty if it has not started. Over meterWidth services, the squares
// are only a proportion of those that are ready.
func (r *liveRow) formatMeter(serviceCount int) string {
	if serviceCount > meterWidth {
		readySquares := r.countReadyServices() * meterWidth / serviceCount
		return formatter.Green.Render(strings.Repeat("▰", readySquares)) + formatter.Faint.Render(strings.Repeat("▱", meterWidth-readySquares))
	}

	readyCount, failedCount, startingCount := 0, 0, 0
	for _, service := range r.services {
		if service.isReady() {
			readyCount++
		} else if service.status == event.Failed {
			failedCount++
		} else {
			startingCount++
		}
	}
	return formatter.Green.Render(strings.Repeat("▰", readyCount)) +
		formatter.Yellow.Render(strings.Repeat("▰", startingCount)) +
		formatter.Red.Render(strings.Repeat("▰", failedCount)) +
		formatter.Faint.Render(strings.Repeat("▱", serviceCount-readyCount-failedCount-startingCount))
}

// formatContent returns what an installation that is done has.
func (r *liveRow) formatContent() string {
	if r.nodeID == imagesRowID {
		content := plan.FormatImageCount(r.images.planned)
		if r.images.kept > 0 && r.action == event.Action(plan.ActionRemove) {
			content += fmt.Sprintf(", %d still in use", r.images.kept)
		}
		return content
	}
	switch serviceCount := max(r.serviceCount, len(r.services)); serviceCount {
	case 0:
		return ""
	case 1:
		return "1 service"
	default:
		return fmt.Sprintf("%d services", serviceCount)
	}
}

func formatService(service *liveService) []string {
	name := formatOnOneLine(service.name)
	text := formatOnOneLine(service.text)
	switch service.status {
	case event.Done, event.Unchanged:
		return []string{formatter.Green.Render("✔") + " " + name, formatter.Faint.Render(text)}
	case event.Failed:
		return []string{formatter.Red.Render("✖") + " " + name, formatter.Red.Render(text)}
	case event.Canceled:
		return []string{formatter.Yellow.Render("!") + " " + name, "canceled"}
	}
	return []string{formatter.Yellow.Render("◌") + " " + name, formatter.Yellow.Render(text)}
}

func formatMessage(message liveMessage, width int) []string {
	if message.isWarning {
		return formatDetail("warning: "+message.text, width, formatter.Yellow)
	}
	return formatDetail(message.text, width, formatter.Faint)
}

// formatDetail returns a text under a row, on as many lines as it needs.
func formatDetail(text string, width int, style lipgloss.Style) []string {
	lines := []string{}
	text = strings.ReplaceAll(text, "\t", " ")
	for line := range strings.SplitSeq(ansi.Wrap(text, max(width-1-len(detailIndent), 20), ""), "\n") {
		lines = append(lines, detailIndent+style.Render(line))
	}
	return lines
}

// formatOnOneLine puts a text on one line, because a cell of a row has only one.
func formatOnOneLine(text string) string {
	return strings.Join(strings.Fields(text), " ")
}

func formatSpinner(startedAt, now time.Time) string {
	return spinnerFrames[int(now.Sub(startedAt)/refreshInterval)%len(spinnerFrames)]
}

// formatElapsed returns a duration in seconds. It is empty under a second.
func formatElapsed(duration time.Duration) string {
	if duration < time.Second {
		return ""
	}
	return duration.Truncate(time.Second).String()
}
