package engine

import (
	"slices"
	"strings"

	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/plan"
)

// ApplyError says that some nodes of an apply failed or did not run.
type ApplyError struct {
	Result *Result
}

// Error returns one sentence. It has the nodes that failed, grouped by reason, then those
// that were canceled, then those that did not run.
func (e *ApplyError) Error() string {
	appliedPlan := e.Result.Plan
	var sentences []string

	// The nodes that failed, by reason
	var reasons []string
	nodeTitlesByReason := map[string][]string{}
	for _, nodeResult := range e.Result.Nodes {
		if nodeResult.Status != event.Failed {
			continue
		}
		node, _ := appliedPlan.Node(nodeResult.ID)
		reason := strings.TrimPrefix(nodeResult.Error, node.Name+": ")
		if nodeResult.Reason != "" {
			reason = string(node.Action) + " failed: " + nodeResult.Reason
		}
		reason = strings.Join(strings.Fields(reason), " ")
		reason = strings.TrimSuffix(reason, ":")
		if nodeTitlesByReason[reason] == nil {
			reasons = append(reasons, reason)
		}
		nodeTitlesByReason[reason] = append(nodeTitlesByReason[reason], appliedPlan.NodeTitle(node))
	}
	for _, reason := range reasons {
		sentences = append(sentences, strings.Join(nodeTitlesByReason[reason], ", ")+": "+reason)
	}

	// The nodes that were canceled
	var canceledTitles []string
	for _, nodeResult := range e.Result.Nodes {
		if nodeResult.Status == event.Canceled {
			node, _ := appliedPlan.Node(nodeResult.ID)
			canceledTitles = append(canceledTitles, appliedPlan.NodeTitle(node))
		}
	}
	if len(canceledTitles) > 0 {
		sentences = append(sentences, "canceled: "+strings.Join(canceledTitles, ", "))
	}

	// The nodes that did not run
	var notRunTitles []string
	for _, nodeResult := range e.Result.Nodes {
		if nodeResult.Status == event.NotRun {
			node, _ := appliedPlan.Node(nodeResult.ID)
			notRunTitles = append(notRunTitles, appliedPlan.NodeTitle(node))
		}
	}
	if len(notRunTitles) > 0 {
		sentences = append(sentences, "not run: "+strings.Join(notRunTitles, ", "))
	}

	return appliedPlan.Stack + ": " + strings.Join(sentences, "; ")
}

// FailedNodes returns the nodes that failed, without those that did not run because of
// them.
func (e *ApplyError) FailedNodes() []plan.NodeResult {
	return slices.DeleteFunc(slices.Clone(e.Result.Nodes), func(nodeResult plan.NodeResult) bool {
		return nodeResult.Status != event.Failed
	})
}

// Unwrap returns the errors of the failed nodes.
func (e *ApplyError) Unwrap() []error {
	var nodeErrors []error
	for _, nodeResult := range e.Result.Nodes {
		if nodeResult.Err != nil {
			nodeErrors = append(nodeErrors, nodeResult.Err)
		}
	}
	return nodeErrors
}
