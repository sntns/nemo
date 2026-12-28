// Package progress prints the events of a command, as text or as JSON.
package progress

import (
	"cmp"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/plan"
)

const (
	// heartbeatDelay is the silence after which the running steps are printed
	// again.
	heartbeatDelay = 15 * time.Second
	// slowStepDuration is the duration from which the end of a step inside a node
	// has its own line.
	slowStepDuration = 10 * time.Second
	// failureLogLines is the number of log lines printed for an installer that
	// failed.
	failureLogLines = 10
)

// TextPrinter prints events as text: a line for each step that starts,
// fails, takes long or has a message, and a summary at the end.
type TextPrinter struct {
	out io.Writer

	mu           sync.Mutex
	runningSteps map[stepKey]*runningStep
	endedNodes   map[event.Status]int
	logs         event.LogTail
	heartbeat    *time.Timer
	imageNames   plan.ImageNameFormatter
	// plannedLoads counts the images to load, which are printed as one line.
	plannedLoads int
}

// stepKey identifies a step. The step of the whole command has no node, and the
// step of a whole node has no resource.
type stepKey struct {
	node     string
	resource string
	action   event.Action
}

type runningStep struct {
	startedAt time.Time
	lastEvent event.Event
}

// NewTextPrinter returns a printer that writes to out.
func NewTextPrinter(out io.Writer) *TextPrinter {
	return &TextPrinter{
		out:          out,
		runningSteps: map[stepKey]*runningStep{},
		endedNodes:   map[event.Status]int{},
		logs:         event.LogTail{MaxLines: failureLogLines},
		imageNames:   plan.ImageNameFormatter{},
	}
}

// Emit prints an event.
func (p *TextPrinter) Emit(e event.Event) {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.logs.Emit(e)
	if image, ok := parseImageID(e.NodeID); ok {
		p.imageNames.AddImage(image)
	}
	if image, ok := parseImageID(e.Resource); ok {
		p.imageNames.AddImage(image)
	}

	// The images to load are printed as one line, at the first event that is not
	// about them.
	if e.Kind == event.Plan && e.Action == event.Action(plan.ActionLoad) {
		p.plannedLoads++
		return
	}
	if p.plannedLoads > 0 {
		p.printLine(e.Time, fmt.Sprintf("plan: %s: load %s that the target does not have", e.Stack, plan.FormatImageCount(p.plannedLoads)))
		p.plannedLoads = 0
	}

	switch e.Kind {
	case event.Plan:
		action := string(e.Action)
		if action != "" && e.Text != "" {
			action += ", "
		}
		p.printLine(e.Time, "plan: "+formatSubject(withImageNames(p.imageNames, e))+action+e.Text)
	case event.Warning:
		e = withImageNames(p.imageNames, e)
		resource := formatResource(e)
		if resource != "" {
			resource += ": "
		}
		p.printLine(e.Time, "warning: "+formatSubject(e)+resource+e.Text)
	case event.Step:
		if !e.Status.IsEnded() {
			p.printRunningStep(e)
		} else if e.Resource != "" {
			p.printEndedResource(e)
		} else if e.NodeID != "" {
			p.printEndedNode(e)
		} else {
			p.printEndedCommand(e)
		}
	}
}

func (p *TextPrinter) printRunningStep(e event.Event) {
	key := stepKey{node: e.NodeID, resource: e.Resource, action: e.Action}
	step, ok := p.runningSteps[key]
	if !ok {
		p.runningSteps[key] = &runningStep{startedAt: time.Now(), lastEvent: e}
	} else {
		if step.lastEvent.Text == e.Text {
			return
		}
		step.lastEvent = e
	}
	if e.NodeID == "" && e.Resource == "" {
		// The command itself has no line.
		p.resetHeartbeat()
		return
	}
	e = withImageNames(p.imageNames, e)
	p.printLine(e.Time, formatSubject(e)+formatRunningStep(e, 0))
}

func (p *TextPrinter) printEndedResource(e event.Event) {
	duration, started := p.finishStep(e)
	if e.Status != event.Failed && e.Text == "" && duration < slowStepDuration {
		return
	}
	e = withImageNames(p.imageNames, e)
	p.printLine(e.Time, formatSubject(e)+formatEndedStep(e, started, duration))
}

func (p *TextPrinter) printEndedNode(e event.Event) {
	duration, started := p.finishStep(e)
	for key := range p.runningSteps {
		if key.node == e.NodeID {
			delete(p.runningSteps, key)
		}
	}
	p.endedNodes[e.Status]++

	namedEvent := withImageNames(p.imageNames, e)
	p.printLine(e.Time, formatSubject(namedEvent)+formatEndedStep(namedEvent, started, duration))
	if e.Status == event.Failed {
		for _, logLine := range p.logs.ListLines(e) {
			_, _ = fmt.Fprintf(p.out, "         | %s\n", logLine)
		}
	}
}

// printEndedCommand prints the summary of a command that succeeded. main prints
// the error of one that failed.
func (p *TextPrinter) printEndedCommand(e event.Event) {
	duration, _ := p.finishStep(e)
	clear(p.runningSteps)
	if e.Status == event.Done && len(p.endedNodes) > 0 {
		counts := []string{}
		for _, status := range slices.Sorted(maps.Keys(p.endedNodes)) {
			counts = append(counts, fmt.Sprintf("%d %s", p.endedNodes[status], status))
		}
		p.printLine(e.Time, fmt.Sprintf("%s: %s: %s%s", e.Stack, e.Operation, strings.Join(counts, ", "), formatDuration(duration)))
	}
	if p.heartbeat != nil {
		p.heartbeat.Stop()
	}
}

// finishStep removes a running step and returns how long it lasted. started is
// false if the step was not running.
func (p *TextPrinter) finishStep(e event.Event) (duration time.Duration, started bool) {
	key := stepKey{node: e.NodeID, resource: e.Resource, action: e.Action}
	step, ok := p.runningSteps[key]
	if !ok {
		return 0, false
	}
	delete(p.runningSteps, key)
	return time.Since(step.startedAt).Round(time.Second), true
}

func (p *TextPrinter) printLine(at time.Time, line string) {
	_, _ = fmt.Fprintf(p.out, "%s %s\n", at.Local().Format(time.TimeOnly), line)
	p.resetHeartbeat()
}

func (p *TextPrinter) resetHeartbeat() {
	if p.heartbeat == nil {
		p.heartbeat = time.AfterFunc(heartbeatDelay, p.printRunningSteps)
		return
	}
	p.heartbeat.Reset(heartbeatDelay)
}

// printRunningSteps prints the running steps again, each with the last line of
// its log. It skips a step when another running step is a part of it.
func (p *TextPrinter) printRunningSteps() {
	p.mu.Lock()
	defer p.mu.Unlock()

	if len(p.runningSteps) == 0 {
		return
	}
	keys := slices.SortedFunc(maps.Keys(p.runningSteps), func(a, b stepKey) int {
		return cmp.Or(cmp.Compare(a.node, b.node), cmp.Compare(a.resource, b.resource))
	})
	for _, key := range keys {
		hasStepInside := false
		for _, otherKey := range keys {
			if otherKey == key {
				continue
			}
			if key.resource == "" && (key.node == "" || key.node == otherKey.node) {
				hasStepInside = true
			}
		}
		if hasStepInside {
			continue
		}

		step := p.runningSteps[key]
		e := withImageNames(p.imageNames, step.lastEvent)
		duration := time.Since(step.startedAt).Round(time.Second)
		line := formatSubject(e) + "still " + formatRunningStep(e, duration)
		logLines := p.logs.ListLines(step.lastEvent)
		if len(logLines) > 0 {
			line += ", last log line: " + logLines[len(logLines)-1]
		}
		p.printLine(time.Now(), line)
	}
	p.resetHeartbeat()
}

// withImageNames returns the event with the names of its images in place of
// their digests.
func withImageNames(imageNames plan.ImageNameFormatter, e event.Event) event.Event {
	if image, ok := parseImageID(e.NodeID); ok {
		e.NodeID = plan.NodeID(plan.KindImage, imageNames.FormatImage(image))
	}
	if image, ok := parseImageID(e.Resource); ok {
		e.Resource = plan.NodeID(plan.KindImage, imageNames.FormatImage(image))
	}
	return e
}

// parseImageID returns the image of the ID of a node or of a resource.
func parseImageID(id string) (string, bool) {
	if image, ok := strings.CutPrefix(id, plan.LoadImageNodeID("")); ok {
		return image, true
	}
	return strings.CutPrefix(id, plan.NodeID(plan.KindImage, ""))
}
