// Package planner makes the plan of an up or of a down from the manifest, the
// records and what the target has. It is given all of it, and reads nothing
// itself. The CLI and Terraform differ by the Policy alone.
package planner

import (
	"slices"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/plan"
	"github.com/sntns/nemo/next/pkg/records"
)

// planner has the plan while it is made.
type planner struct {
	input Input
	// desiredInstallations are those of the manifest, by name.
	desiredInstallations map[string]DesiredInstallation
	// recordedInstallations is empty without records.
	recordedInstallations map[string]*records.Installation
	nodes                 map[string]*plan.Node
	problems              errdefs.Diagnostics
	warnings              errdefs.Diagnostics
}

func newPlanner(input Input) *planner {
	desiredInstallations := map[string]DesiredInstallation{}
	for _, desiredInstallation := range input.Desired {
		desiredInstallations[desiredInstallation.Name] = desiredInstallation
	}
	var recordedInstallations map[string]*records.Installation
	if input.Records != nil {
		recordedInstallations = input.Records.Installations
	}
	return &planner{
		input:                 input,
		desiredInstallations:  desiredInstallations,
		recordedInstallations: recordedInstallations,
		nodes:                 map[string]*plan.Node{},
		problems:              slices.Clone(input.Problems),
		warnings:              slices.Clone(input.Warnings),
	}
}

// isRequested returns true if the command is about the installation: it names it,
// or it names none.
func isRequested(request plan.Request, installationName string) bool {
	return len(request.Installations) == 0 || slices.Contains(request.Installations, installationName)
}

// canPlanInstallation returns true if the plan may install or upgrade it.
func (p *planner) canPlanInstallation(desiredInstallation DesiredInstallation) bool {
	return !desiredInstallation.External && !desiredInstallation.Ignored && isRequested(p.input.Request, desiredInstallation.Name)
}

// isInstalledAfterPlan returns true if the installation is on this target once the
// plan ran.
func (p *planner) isInstalledAfterPlan(installationName string) bool {
	node, isPlanned := p.nodes[plan.NodeID(plan.KindInstallation, installationName)]
	if isPlanned {
		return node.Action != plan.ActionUninstall
	}
	return p.recordedInstallations[installationName].IsPresent()
}
