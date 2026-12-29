package planner

import (
	"fmt"
	"maps"
	"slices"

	"github.com/sntns/nemo/pkg/errdefs"
	"github.com/sntns/nemo/pkg/plan"
)

// checkUninstallSources refuses an uninstall that takes an output of another installation
// which cannot give it. An install or an upgrade that goes before the uninstall may still
// record this output, so the nodes must be in order.
func (p *planner) checkUninstallSources() {
	for _, nodeID := range slices.Sorted(maps.Keys(p.nodes)) {
		node := p.nodes[nodeID]
		if node.Kind != plan.KindInstallation || node.Action != plan.ActionUninstall {
			continue
		}
		uninstallInput := p.input.Uninstalls[node.Name]
		for _, parameterName := range uninstallInput.UnknownParameters {
			sourceName := uninstallInput.DependencySources[parameterName]
			sourceNodeID := plan.NodeID(plan.KindInstallation, sourceName)
			if slices.Contains(node.DependsOn, sourceNodeID) && p.nodes[sourceNodeID].Action != plan.ActionUninstall {
				continue
			}

			reason := "but this output is not in the records"
			remedy := errdefs.Remedy{
				Code:         errdefs.RemedyGiveParameterAgain,
				Installation: node.Name,
				Inputs:       []string{parameterName},
			}
			invalidReason := uninstallInput.InvalidOutputs[parameterName]
			switch {
			case invalidReason != "":
				reason = "which is not valid: " + invalidReason
			case slices.Contains(p.input.ExternalInstallations, sourceName):
				reason = "which is external and does not give this output"
				remedy = errdefs.Remedy{
					Code:         errdefs.RemedyGiveOutput,
					Installation: sourceName,
				}
			}
			p.problems = append(p.problems, errdefs.NewErrorDiagnostic(node.Name, errdefs.ErrPrecondition, "parameter %s takes an output of %s, %s", parameterName, sourceName, reason).
				WithDetail(fmt.Sprintf("The uninstall of %s needs this parameter.", node.Name)).
				WithRemedy(remedy))
		}
	}
}
