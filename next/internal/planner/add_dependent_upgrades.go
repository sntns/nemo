package planner

import (
	"maps"
	"slices"

	"github.com/sntns/nemo/next/pkg/plan"
)

// addDependentUpgrades upgrades the installations that take an output of one that
// runs: its value is known once that one ran. An upgrade that is added may give
// outputs too, so it starts again until it adds none.
func (p *planner) addDependentUpgrades() {
	isNodeAdded := true
	for isNodeAdded {
		isNodeAdded = false
		for _, desiredInstallation := range p.input.Desired {
			if !p.canPlanInstallation(desiredInstallation) {
				continue
			}
			nodeID := plan.NodeID(plan.KindInstallation, desiredInstallation.Name)
			for _, parameterName := range slices.Sorted(maps.Keys(desiredInstallation.DependencySources)) {
				sourceNode, isSourcePlanned := p.nodes[plan.NodeID(plan.KindInstallation, desiredInstallation.DependencySources[parameterName])]
				if !isSourcePlanned || sourceNode.Action == plan.ActionUninstall {
					continue
				}
				node, isPlanned := p.nodes[nodeID]
				if !isPlanned {
					node = &plan.Node{
						ID:               nodeID,
						Kind:             plan.KindInstallation,
						Name:             desiredInstallation.Name,
						Action:           plan.ActionUpgrade,
						Bundle:           &desiredInstallation.Bundle,
						ParametersDigest: DigestParameters(desiredInstallation.Parameters, desiredInstallation.DependencySources),
					}
					p.nodes[nodeID] = node
					isNodeAdded = true
				}
				if !slices.Contains(node.UnknownParameters, parameterName) {
					node.UnknownParameters = append(node.UnknownParameters, parameterName)
					node.Causes = append(node.Causes, plan.Cause{
						Code:    plan.CauseKnownAfterApply,
						Subject: parameterName,
					})
				}
			}
		}
	}
}
