package engine

import (
	"strings"

	"github.com/sntns/nemo/internal/load"
	"github.com/sntns/nemo/pkg/errdefs"
	"github.com/sntns/nemo/pkg/event"
	"github.com/sntns/nemo/pkg/plan"
)

// emitPlan emits what the command is about to do, with the notes and the warnings of
// its plan. The event of an installation has its number of services, for a front end that
// shows how far it is.
func (s *stackSession) emitPlan(stackPlan *plan.Plan, manifestBundles load.ManifestBundles, installedBundles load.InstalledBundles) {
	for _, node := range stackPlan.Nodes {
		serviceCount := 0
		if node.Kind == plan.KindInstallation && node.Action == plan.ActionUninstall {
			serviceCount = len(installedBundles.Bundles[node.Name].ServiceNames)
		} else if node.Kind == plan.KindInstallation {
			serviceCount = len(manifestBundles.Bundles[node.Name].ServiceNames)
		}
		s.events.Emit(event.Event{
			Kind:   event.Plan,
			NodeID: node.ID,
			Action: event.Action(node.Action),
			Text:   node.DescribeAction(),
			Total:  int64(serviceCount),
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
		var remedy *errdefs.Remedy
		if warning.Remedy.Code != "" {
			remedy = &warning.Remedy
		}
		s.events.Emit(event.Event{
			Kind:   event.Warning,
			NodeID: nodeID,
			Text:   warning.Error(),
			Remedy: remedy,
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
