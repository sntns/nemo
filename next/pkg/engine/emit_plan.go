package engine

import (
	"strings"

	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/plan"
)

// emitPlan emits what the command is about to do, with the notes and the warnings of
// its plan.
func (s *stackSession) emitPlan(stackPlan *plan.Plan) {
	for _, node := range stackPlan.Nodes {
		s.events.Emit(event.Event{
			Kind:   event.Plan,
			NodeID: node.ID,
			Action: event.Action(node.Action),
			Text:   node.DescribeAction(),
		})
	}
	for _, note := range stackPlan.Notes {
		s.events.Emit(event.Event{
			Kind:   event.Plan,
			NodeID: s.getDiagnosticNodeID(note.Subject),
			Text:   note.Summary,
		})
	}
	for _, warning := range stackPlan.Warnings {
		// The event names the node: the text does not repeat it.
		nodeID := s.getDiagnosticNodeID(warning.Subject)
		warning.Subject = ""
		s.events.Emit(event.Event{
			Kind:   event.Warning,
			NodeID: nodeID,
			Text:   warning.Error(),
		})
	}
}

// getDiagnosticNodeID returns the ID of the node that a diagnostic is about. It is empty for
// a diagnostic about the stack.
func (s *stackSession) getDiagnosticNodeID(subject string) string {
	if subject == s.manifest.Name {
		return ""
	}
	if strings.Contains(subject, ":") {
		return subject // it is a node ID already
	}
	return plan.NodeID(plan.KindInstallation, subject)
}
