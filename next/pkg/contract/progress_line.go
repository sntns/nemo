package contract

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/sntns/nemo/next/pkg/event"
)

// The kinds of a ProgressLine.
const (
	LineKindPhase   = "phase"
	LineKindService = "service"
	LineKindJob     = "job"
	LineKindObject  = "object"
	LineKindWarning = "warning"
	LineKindError   = "error"
	// LineKindUnchanged means that the action changed nothing on the target.
	LineKindUnchanged = "unchanged"
)

// ProgressLine is a line that gill prints, in JSON. It has the fields of docker
// compose --progress json.
type ProgressLine struct {
	Kind    string `json:"kind"`
	ID      string `json:"id,omitempty"`
	Status  string `json:"status,omitempty"`
	Text    string `json:"text,omitempty"`
	Error   string `json:"error,omitempty"`
	Current int64  `json:"current,omitempty"`
	Total   int64  `json:"total,omitempty"`
}

// NewProgressSink returns the sink that gill uses when nemo runs it. It prints
// each event as a ProgressLine. ToEvent does the opposite.
func NewProgressSink(out io.Writer) event.Sink {
	encoder := json.NewEncoder(out)
	return event.SinkFunc(func(progressEvent event.Event) {
		if progressEvent.Kind == event.Log {
			fmt.Fprintln(out, progressEvent.Text)
			return
		}

		progressLine := ProgressLine{
			Kind:    LineKindObject,
			ID:      progressEvent.Resource,
			Status:  string(progressEvent.Status),
			Text:    progressEvent.Text,
			Current: progressEvent.Current,
			Total:   progressEvent.Total,
		}
		if progressEvent.Kind == event.Warning {
			progressLine.Kind = LineKindWarning
		} else {
			// For an object such as volume:shop_data, the ID is the whole
			// resource.
			resourceKind, resourceID, _ := strings.Cut(progressEvent.Resource, ":")
			switch resourceKind {
			case LineKindService, LineKindJob, LineKindPhase:
				progressLine.Kind = resourceKind
				progressLine.ID = resourceID
			}
		}
		if progressEvent.Status == event.Failed {
			progressLine.Error = progressEvent.Text
			progressLine.Text = ""
		}
		_ = encoder.Encode(progressLine) //nolint:errcheck // gill has no other place to report it
	})
}

// ParseProgressLine parses a line that an installer printed. It returns false
// if the line is not a ProgressLine.
func ParseProgressLine(text []byte) (ProgressLine, bool) {
	var progressLine ProgressLine
	if err := json.Unmarshal(text, &progressLine); err != nil {
		return ProgressLine{}, false
	}
	if progressLine.Kind == "" {
		return ProgressLine{}, false
	}
	return progressLine, true
}

// ToEvent returns the event of a line. Do not call it for LineKindError or
// LineKindUnchanged: these lines describe the whole run, not an event.
func (l ProgressLine) ToEvent() event.Event {
	text := l.Text
	if l.Error != "" {
		text = l.Error
	}

	if l.Kind == LineKindWarning {
		return event.Event{
			Kind:     event.Warning,
			Resource: l.ID,
			Text:     text,
			Current:  l.Current,
			Total:    l.Total,
		}
	}

	resource := l.Kind + ":" + l.ID
	if l.Kind == LineKindObject {
		resource = l.ID
	}
	status := event.Status(l.Status)
	if l.Error != "" {
		status = event.Failed
	}
	// A status that this nemo does not know is taken for a step that is still
	// running.
	switch status {
	case event.Done, event.Unchanged, event.Failed, event.Canceled:
	default:
		status = event.Working
	}
	return event.Event{
		Kind:     event.Step,
		Resource: resource,
		Status:   status,
		Text:     text,
		Current:  l.Current,
		Total:    l.Total,
	}
}
