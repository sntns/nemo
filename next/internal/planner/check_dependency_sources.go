package planner

import (
	"fmt"
	"maps"
	"slices"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/plan"
)

// checkDependencySources refuses an installation that takes an output of another
// one which cannot give it.
func (p *planner) checkDependencySources() {
	for _, desiredInstallation := range p.input.Desired {
		_, isPlanned := p.nodes[plan.NodeID(plan.KindInstallation, desiredInstallation.Name)]
		if !isPlanned || desiredInstallation.External {
			continue
		}
		for _, parameterName := range slices.Sorted(maps.Keys(desiredInstallation.DependencySources)) {
			sourceName := desiredInstallation.DependencySources[parameterName]
			sourceNode, isSourcePlanned := p.nodes[plan.NodeID(plan.KindInstallation, sourceName)]
			if isSourcePlanned && sourceNode.Action != plan.ActionUninstall {
				continue
			}
			isSourceExternal := p.desiredInstallations[sourceName].External
			isSourceInstalled := p.recordedInstallations[sourceName].IsPresent()
			isOutputUnknown := slices.Contains(desiredInstallation.UnknownParameters, parameterName)
			invalidReason := desiredInstallation.InvalidOutputs[parameterName]

			// In any other case there is nothing to add: the output is known, or another
			// problem says why the source is not in the plan.
			switch {
			case invalidReason != "":
				p.problems = append(p.problems, errdefs.NewErrorDiagnostic(desiredInstallation.Name, errdefs.ErrPrecondition, "parameter %s takes an output of %s, which is not valid: %s", parameterName, sourceName, invalidReason).
					WithDetail(fmt.Sprintf("Set a value for parameter %s, or change the output of %s.", parameterName, sourceName)))
			case isSourceExternal && isOutputUnknown:
				p.problems = append(p.problems, errdefs.NewErrorDiagnostic(desiredInstallation.Name, errdefs.ErrPrecondition, "parameter %s takes an output of %s, which is external and does not give this output", parameterName, sourceName).
					WithRemedy(errdefs.Remedy{
						Code:         errdefs.RemedyGiveOutput,
						Installation: sourceName,
					}))
			case !isSourceExternal && !isSourceInstalled && !isRequested(p.input.Request, sourceName):
				p.problems = append(p.problems, errdefs.NewErrorDiagnostic(desiredInstallation.Name, errdefs.ErrPrecondition, "parameter %s takes an output of %s, which is not installed", parameterName, sourceName).
					WithDetail(fmt.Sprintf("Name %s in the command too, or name no installation to act on the whole stack.", sourceName)))
			case !isSourceExternal && isSourceInstalled && isOutputUnknown:
				p.problems = append(p.problems, errdefs.NewErrorDiagnostic(desiredInstallation.Name, errdefs.ErrPrecondition, "parameter %s takes an output of %s, but this output is not in the records", parameterName, sourceName).
					WithDetail(fmt.Sprintf("Upgrade %s to record its outputs, or set a value for parameter %s.", sourceName, parameterName)))
			}
		}
	}
}
