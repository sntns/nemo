package planner

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/plan"
)

// lostOutputRuns are the run that lost an output, and the last run that recorded a value of
// this output, which is empty if there is none.
type lostOutputRuns struct {
	lostRunID  string
	olderRunID string
}

// warnLostOutputs warns of the runs that start from old outputs of their bundle,
// because those of a later run were lost.
func (p *planner) warnLostOutputs() {
	for _, nodeID := range slices.Sorted(maps.Keys(p.nodes)) {
		node := p.nodes[nodeID]
		recordedInstallation := p.recordedInstallations[node.Name]
		if node.Kind != plan.KindInstallation || recordedInstallation == nil {
			continue
		}
		outputSources := p.desiredInstallations[node.Name].OutputSources
		if node.Action == plan.ActionUninstall {
			outputSources = p.input.Uninstalls[node.Name].OutputSources
		}

		// There is one warning for all the outputs that a run lost.
		outputNamesByRuns := map[lostOutputRuns][]string{}
		for _, outputName := range slices.Compact(slices.Sorted(maps.Values(outputSources))) {
			output := recordedInstallation.Outputs[outputName]
			if output.LostRunID == "" {
				continue
			}
			runs := lostOutputRuns{
				lostRunID:  output.LostRunID,
				olderRunID: output.RunID,
			}
			outputNamesByRuns[runs] = append(outputNamesByRuns[runs], outputName)
		}
		sortedRuns := slices.SortedFunc(maps.Keys(outputNamesByRuns), func(a, b lostOutputRuns) int {
			return cmp.Or(cmp.Compare(a.lostRunID, b.lostRunID), cmp.Compare(a.olderRunID, b.olderRunID))
		})
		for _, runs := range sortedRuns {
			outputNames := strings.Join(outputNamesByRuns[runs], ", ")
			summary := fmt.Sprintf("could not read the last value of output %s (run %s), so the %s uses an older value (run %s)", outputNames, runs.lostRunID, node.Action, runs.olderRunID)
			if runs.olderRunID == "" {
				summary = fmt.Sprintf("could not read the last value of output %s (run %s), so the %s runs without this value", outputNames, runs.lostRunID, node.Action)
			}
			p.warnings = append(p.warnings, errdefs.Diagnostic{
				Severity: errdefs.SeverityWarning,
				Subject:  node.Name,
				Summary:  summary,
			})
		}
	}
}
