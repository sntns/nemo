package enginetest

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/sntns/nemo/next/pkg/event"
)

// maxSilence is the longest time that a command may print nothing.
const maxSilence = 3 * time.Second

// Tape records on one timeline the calls of a command to its plugins, and the events that
// it emits. Each call lasts as long as on a real target. A test uses it in a bubble of
// synctest, where the time passes at once.
type Tape struct {
	mutex     sync.Mutex
	startedAt time.Time
	entries   []tapeEntry
	events    []event.Event
	// pulledImages are the images of the installers that ran: the target has them.
	pulledImages map[string]bool
}

// tapeEntry is a call, or a line that the user sees.
type tapeEntry struct {
	// startOffset and endOffset are the times since the start of the tape. endOffset is
	// -1 for a call that has not ended.
	startOffset time.Duration
	endOffset   time.Duration
	isLine      bool
	text        string
}

// NewTape returns an empty tape that starts now.
func NewTape() *Tape {
	return &Tape{
		startedAt:    time.Now(),
		pulledImages: map[string]bool{},
	}
}

// Rewind removes the entries and restarts the timeline, for another command.
func (t *Tape) Rewind() {
	t.mutex.Lock()
	defer t.mutex.Unlock()
	t.startedAt = time.Now()
	t.entries = nil
	t.events = nil
}

// RecordCall adds a call. The caller must call endCall when the call has ended.
func (t *Tape) RecordCall(format string, args ...any) (endCall func()) {
	t.mutex.Lock()
	defer t.mutex.Unlock()
	callStartedAt := t.startedAt
	entryIndex := len(t.entries)
	t.entries = append(t.entries, tapeEntry{
		startOffset: time.Since(t.startedAt),
		endOffset:   -1,
		text:        fmt.Sprintf(format, args...),
	})
	return func() {
		t.mutex.Lock()
		defer t.mutex.Unlock()
		// After Rewind, the entry is gone.
		if t.startedAt.Equal(callStartedAt) {
			t.entries[entryIndex].endOffset = time.Since(t.startedAt)
		}
	}
}

// RecordLine adds a line that the user sees.
func (t *Tape) RecordLine(text string) {
	t.mutex.Lock()
	defer t.mutex.Unlock()
	lineOffset := time.Since(t.startedAt)
	t.entries = append(t.entries, tapeEntry{
		startOffset: lineOffset,
		endOffset:   lineOffset,
		isLine:      true,
		text:        text,
	})
}

// Screen returns a writer that writes to the terminal, and adds each line to the tape.
func (t *Tape) Screen(terminal io.Writer) io.Writer {
	return tapedScreen{
		tape:     t,
		terminal: terminal,
	}
}

type tapedScreen struct {
	tape     *Tape
	terminal io.Writer
}

func (s tapedScreen) Write(data []byte) (int, error) {
	for line := range strings.Lines(string(data)) {
		s.tape.RecordLine(strings.TrimRight(line, "\n"))
	}
	return s.terminal.Write(data)
}

// Emit adds an event, with all its fields except its time.
func (t *Tape) Emit(emittedEvent event.Event) {
	t.mutex.Lock()
	t.events = append(t.events, emittedEvent)
	t.mutex.Unlock()

	eventJSON, _ := json.Marshal(emittedEvent)
	var fields map[string]any
	_ = json.Unmarshal(eventJSON, &fields)
	var fieldTexts []string
	for _, fieldName := range []string{"stack", "operation", "kind", "node", "run", "resource", "action", "status", "current", "total", "text", "reason"} {
		fieldValue, isPresent := fields[fieldName]
		if !isPresent {
			continue
		}
		fieldText := fmt.Sprint(fieldValue)
		if fieldName == "run" {
			// The end of the ID is enough to tell two runs apart.
			fieldText = "…" + fieldText[max(0, len(fieldText)-4):]
		}
		fieldTexts = append(fieldTexts, fieldName+"="+fieldText)
	}
	t.RecordLine(strings.Join(fieldTexts, " "))
}

// Events returns the events of the command.
func (t *Tape) Events() []event.Event {
	t.mutex.Lock()
	defer t.mutex.Unlock()
	return slices.Clone(t.events)
}

// String returns the timeline, with the calls on the left and the lines on the right.
func (t *Tape) String() string {
	t.mutex.Lock()
	defer t.mutex.Unlock()
	var text strings.Builder
	for _, entry := range t.entries {
		if entry.isLine {
			fmt.Fprintf(&text, "%7.1fs %-52s | %s\n", entry.startOffset.Seconds(), "", entry.text)
			continue
		}
		callText := entry.text
		callDuration := entry.endOffset - entry.startOffset
		if callDuration >= time.Second {
			callText += fmt.Sprintf(" (%.0fs)", callDuration.Seconds())
		}
		fmt.Fprintf(&text, "%7.1fs %-52s |\n", entry.startOffset.Seconds(), callText)
	}
	return text.String()
}

// Silence is a time without a line, with the calls that were running.
type Silence struct {
	Lasted time.Duration
	After  string
	Waited []string
}

func (s Silence) String() string {
	return fmt.Sprintf("%.0fs after %q: %s", s.Lasted.Seconds(), s.After, strings.Join(s.Waited, ", "))
}

// ListSilences returns the silences that are longer than maxSilence.
func (t *Tape) ListSilences() []Silence {
	t.mutex.Lock()
	defer t.mutex.Unlock()

	// The end of the tape ends the last silence, as a line does.
	lines := []tapeEntry{}
	for _, entry := range t.entries {
		if entry.isLine {
			lines = append(lines, entry)
		}
	}
	lines = append(lines, tapeEntry{startOffset: time.Since(t.startedAt)})

	var silences []Silence
	previousLine := tapeEntry{text: "the command started"}
	for _, line := range lines {
		silenceDuration := line.startOffset - previousLine.startOffset
		if silenceDuration >= maxSilence {
			var waitedCalls []string
			for _, entry := range t.entries {
				waitStart := max(entry.startOffset, previousLine.startOffset)
				waitEnd := min(entry.endOffset, line.startOffset)
				if !entry.isLine && waitEnd-waitStart >= time.Second {
					waitedCalls = append(waitedCalls, entry.text)
				}
			}
			silences = append(silences, Silence{
				Lasted: silenceDuration,
				After:  previousLine.text,
				Waited: waitedCalls,
			})
		}
		previousLine = line
	}
	return silences
}

// sleep waits for a duration, or until ctx ends.
func sleep(ctx context.Context, duration time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(duration):
		return nil
	}
}
