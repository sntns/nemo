package status

import (
	"cmp"
	"maps"
	"slices"
	"strings"
)

// Result is the status of an installation, or the reason why it is unknown.
type Result struct {
	State State `json:"state"`
	// Report is empty if State is Unknown.
	Report Report `json:"report,omitzero"`
	// Reason is why State is Unknown.
	Reason string `json:"reason,omitempty"`
	// PrintedText is what the action printed when it wrote no report. It is
	// only shown to the user: nemo does not read a state in it.
	PrintedText string `json:"printedText,omitempty"`
}

// NewResult returns the status of an installation whose action wrote a report.
func NewResult(report Report) Result {
	if report.Status == Unknown {
		return NewUnknownResult(cmp.Or(report.Message, "the bundle gives no reason"))
	}
	return Result{State: report.Status, Report: report}
}

// NewUnknownResult returns the status of an installation whose action gave none.
func NewUnknownResult(reason string) Result {
	return Result{State: Unknown, Reason: reason}
}

// String returns the state and its message. If the bundle has no message, it
// uses the messages of the components that are not Ready.
func (r Result) String() string {
	if r.State == Unknown {
		return "unknown: " + r.Reason
	}
	message := r.Report.Message
	if message == "" {
		componentMessages := []string{}
		for _, componentName := range slices.Sorted(maps.Keys(r.Report.Components)) {
			component := r.Report.Components[componentName]
			if component.Status == Ready {
				continue
			}
			componentMessage := cmp.Or(component.Message, string(component.Status))
			componentMessages = append(componentMessages, componentName+" "+componentMessage)
		}
		message = strings.Join(componentMessages, "; ")
	}
	if message == "" {
		return string(r.State)
	}
	return string(r.State) + ": " + message
}
