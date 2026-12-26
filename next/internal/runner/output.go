package runner

import (
	"bytes"
	"strings"

	"github.com/sntns/nemo/next/pkg/contract"
	"github.com/sntns/nemo/next/pkg/event"
)

// installerOutput receives what an installer prints, and emits an event for each
// line. A line is emitted whole: the event bus would not recognize a secret that is
// cut in two.
type installerOutput struct {
	events event.Sink
	runID  string
	// isBuiltByNemo is true if the lines are the progress lines of nemo's contract.
	// Another tool may print the same JSON with another meaning.
	isBuiltByNemo bool

	// pendingLine is the start of a line whose end was not read yet.
	pendingLine []byte
	// reason is the last failure that the installer printed.
	reason string
	// unchanged is true if the installer printed that it changed nothing.
	unchanged bool
}

func (o *installerOutput) Write(data []byte) (int, error) {
	remainingData := data
	for {
		linePart, nextLines, hasLineEnd := bytes.Cut(remainingData, []byte("\n"))
		o.pendingLine = append(o.pendingLine, linePart...)
		if !hasLineEnd {
			return len(data), nil
		}
		o.endLine()
		remainingData = nextLines
	}
}

// endLine emits the pending line. It is also called after the last write: the last
// line may have no line break.
func (o *installerOutput) endLine() {
	line := strings.TrimRight(string(o.pendingLine), "\r")
	o.pendingLine = o.pendingLine[:0]
	if line == "" {
		return
	}

	progressLine, ok := contract.ParseProgressLine([]byte(line))
	if !o.isBuiltByNemo || !ok {
		o.events.Emit(event.Event{
			RunID: o.runID,
			Kind:  event.Log,
			Text:  line,
		})
		return
	}

	if progressLine.Kind == contract.LineKindUnchanged {
		o.unchanged = true
		return
	}
	if progressLine.Kind == contract.LineKindError {
		o.reason = progressLine.Error
		if o.reason == "" {
			o.reason = progressLine.Text
		}
		return
	}

	progressEvent := progressLine.ToEvent()
	progressEvent.RunID = o.runID
	if progressEvent.Status == event.Failed && progressEvent.Text != "" {
		// A person reads "service shop_api", not "service:shop_api".
		resource := strings.Replace(progressEvent.Resource, ":", " ", 1)
		o.reason = resource + ": " + progressEvent.Text
	}
	o.events.Emit(progressEvent)
}
