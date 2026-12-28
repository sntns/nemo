package engine

import (
	"github.com/sntns/nemo/next/internal/load"
	"github.com/sntns/nemo/next/internal/sanitize"
	"github.com/sntns/nemo/next/pkg/records"
	"github.com/sntns/nemo/next/pkg/status"
)

// sensitiveText is shown instead of a value that is sensitive.
const sensitiveText = "(sensitive)"

// InvokeResult is the result of a custom action of a bundle.
type InvokeResult struct {
	Installation string `json:"installation"`
	Action       string `json:"action"`
	// Outputs are the outputs that the action wrote. If the action modifies nothing, they
	// are not in the records.
	Outputs map[string]records.Value `json:"outputs,omitempty"`
	// DisplayedOutputs are the outputs to show to the user: they are sanitized, and the
	// sensitive ones are hidden.
	DisplayedOutputs map[string]string `json:"-"`
	// Status is the report of io.cnab.status. It is nil for another action, or if the
	// report cannot be read.
	Status *status.Report `json:"-"`
}

// newInvokeResult returns the result of an action that succeeded.
func (s *stackSession) newInvokeResult(installation load.Installation, action string, outputs map[string][]byte) *InvokeResult {
	document := installation.Bundle.Document
	recordedOutputs := map[string]records.Value{}
	displayedOutputs := map[string]string{}
	for outputName, content := range outputs {
		recordedOutputs[outputName] = records.Value(content)
		displayedOutputs[outputName] = s.events.CleanText(string(content))
		schema := document.Definitions[document.Outputs[outputName].Definition]
		if isWriteOnly(schema) {
			displayedOutputs[outputName] = sensitiveText
		}
	}

	invokeResult := &InvokeResult{
		Installation:     installation.ManifestInstallation.Name,
		Action:           action,
		Outputs:          recordedOutputs,
		DisplayedOutputs: displayedOutputs,
	}
	if !status.IsStatusAction(action) {
		return invokeResult
	}
	statusReport, err := status.Parse(outputs[status.Output])
	if err != nil {
		return invokeResult // Outputs still has what the bundle wrote
	}
	// The report is cleaned once parsed: JSON may escape what has to be hidden.
	cleanedReport := sanitize.Value(statusReport, s.events.CleanText)
	invokeResult.Status = &cleanedReport
	return invokeResult
}
