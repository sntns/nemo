package planner

import (
	"slices"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/plan"
)

// causesOutsideDeclaration are the causes of an upgrade when the manifest and the bundle say
// the same as at the last run.
var causesOutsideDeclaration = []plan.CauseCode{
	plan.CauseConverge,
	plan.CauseForceRecreate,
	plan.CauseKnownAfterApply,
	plan.CauseLastRunFailed,
	plan.CauseObjectChanged,
	plan.CauseStatusDrifted,
}

// checkProjects refuses to install or to upgrade what gill would refuse.
//
// It does not refuse an installation whose declaration is unchanged: the gill of its bundle
// accepted it, and it may know more than the one of this nemo. Nor does it refuse one that
// takes the output of an installation that this up changes: it was checked with the output of
// the last run.
func (p *planner) checkProjects() {
	for _, desiredInstallation := range p.input.Desired {
		if !p.isDeclarationChanged(desiredInstallation.Name) {
			continue
		}
		isOutputChanging := false
		for _, sourceName := range desiredInstallation.DependencySources {
			if p.canOutputsChange(sourceName, map[string]bool{}) {
				isOutputChanging = true
			}
		}
		if isOutputChanging {
			continue
		}
		for _, projectError := range desiredInstallation.ProjectErrors {
			p.problems = append(p.problems, errdefs.NewErrorDiagnostic(desiredInstallation.Name, errdefs.ErrInvalid, "%s", projectError))
		}
	}
}

// isDeclarationChanged is true if this up installs the installation, or if the manifest or
// the bundle says something else than at the last run.
func (p *planner) isDeclarationChanged(installationName string) bool {
	node, isPlanned := p.nodes[plan.NodeID(plan.KindInstallation, installationName)]
	if !isPlanned {
		return false
	}
	if node.Action == plan.ActionInstall {
		return true
	}
	return slices.ContainsFunc(node.Causes, func(cause plan.Cause) bool {
		return !slices.Contains(causesOutsideDeclaration, cause.Code)
	})
}

// canOutputsChange is true if the installation, or one that it takes an output of, changes.
// A run that only converges gives the outputs of the last run.
func (p *planner) canOutputsChange(installationName string, visitedNames map[string]bool) bool {
	if visitedNames[installationName] {
		return false
	}
	visitedNames[installationName] = true
	if p.isDeclarationChanged(installationName) {
		return true
	}
	for _, desiredInstallation := range p.input.Desired {
		if desiredInstallation.Name != installationName {
			continue
		}
		for _, sourceName := range desiredInstallation.DependencySources {
			if p.canOutputsChange(sourceName, visitedNames) {
				return true
			}
		}
	}
	return false
}
