package status

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Report is the output of the action. The other fields that a bundle writes are
// ignored.
type Report struct {
	Status     State             `json:"status"`
	Message    string            `json:"message,omitempty"`
	Components map[string]Report `json:"components,omitempty"`
}

// Parse reads the output of the action.
func Parse(data []byte) (Report, error) {
	var report Report
	if err := json.Unmarshal(data, &report); err != nil {
		return Report{}, fmt.Errorf("status output: %w", err)
	}
	if report.Status == "" {
		return Report{}, fmt.Errorf("status output: status is missing")
	}
	return report.normalizeStates(), nil
}

// normalizeStates puts each state on one line, because a bundle may write any
// text there.
func (r Report) normalizeStates() Report {
	words := strings.Fields(string(r.Status))
	r.Status = State(strings.Join(words, " "))
	for componentName, component := range r.Components {
		r.Components[componentName] = component.normalizeStates()
	}
	return r
}

// WorstState returns the worst state of the bundle and its components.
func (r Report) WorstState() State {
	worstState := r.Status
	for _, component := range r.Components {
		worstState = WorstState(worstState, component.WorstState())
	}
	return worstState
}

// FormatLines returns the lines to print for a report. There is one line for
// the bundle, then one for each component that is not Ready or that has a
// message.
func (r Report) FormatLines() []string {
	return r.appendLines(nil, "")
}

// appendLines appends the lines of a component and of its own components. The
// path of the bundle is empty.
func (r Report) appendLines(lines []string, path string) []string {
	if path == "" || r.Status != Ready || r.Message != "" {
		line := string(r.Status)
		if path != "" {
			line = path + " " + line
		}
		if r.Message != "" {
			line += ": " + r.Message
		}
		lines = append(lines, line)
	}
	for _, componentName := range slices.Sorted(maps.Keys(r.Components)) {
		componentPath := componentName
		if path != "" {
			componentPath = path + "/" + componentName
		}
		lines = r.Components[componentName].appendLines(lines, componentPath)
	}
	return lines
}
