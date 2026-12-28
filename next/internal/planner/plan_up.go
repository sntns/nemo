package planner

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/plan"
)

// PlanUp plans an up. Its error is errdefs.Diagnostics, with everything that is
// wrong.
func PlanUp(input Input) (*plan.Plan, error) {
	// Without this, the up would recreate the networks of these services, which stops
	// them, then fail on their names.
	if len(input.ServicesWithoutInstallation) > 0 {
		return nil, errdefs.Diagnostics{newServicesWithoutInstallationError(input)}
	}
	upPlanner := newPlanner(input)

	for _, installationName := range input.Installations {
		_, isDesired := upPlanner.desiredInstallations[installationName]
		recordedInstallation := upPlanner.recordedInstallations[installationName]
		isNeverInstalled := recordedInstallation != nil && recordedInstallation.LastAppliedRun.Action == ""
		if isDesired || recordedInstallation.IsPresent() || isNeverInstalled {
			continue
		}
		upPlanner.problems = append(upPlanner.problems, errdefs.NewErrorDiagnostic(installationName, errdefs.ErrInvalid, "installation %s not found in %s or in the records", installationName, input.ManifestName))
	}

	if len(input.InstallationsWithServices) > 0 {
		upPlanner.warnings = append(upPlanner.warnings, errdefs.Diagnostic{
			Severity: errdefs.SeverityWarning,
			Subject:  input.Stack,
			Summary:  fmt.Sprintf("no installation is recorded here, but services of %s are running on %s", strings.Join(input.InstallationsWithServices, ", "), input.Target),
			Detail:   "They will be installed again. If the stack has records in another location (the folder NEMO_HOME, by default ~/.nemo, of another user or computer, a Terraform state, or a shared location), those records will not be updated.",
		})
	}

	upPlanner.planNetworks()
	upPlanner.planVolumes()
	for _, desiredInstallation := range input.Desired {
		if upPlanner.canPlanInstallation(desiredInstallation) {
			upPlanner.planInstallation(desiredInstallation)
		}
	}
	upPlanner.checkDeclaredNames()
	upPlanner.addDependentUpgrades()
	upPlanner.checkDependencySources()
	upPlanner.checkProjects()
	for _, installation := range ListInstallationsToUninstallForUp(input.Request, input.ManifestName, input.Desired, input.Records) {
		upPlanner.planUninstall(installation.Name, installation.Cause)
	}
	upPlanner.planImageLoads()
	upPlanner.planNetworkRemovals()
	upPlanner.orderUpNodes()

	// If only the address of a bundle changed, only the records are updated.
	notes := slices.Clone(input.Notes)
	var relocatedInstallations []string
	for _, desiredInstallation := range input.Desired {
		_, isPlanned := upPlanner.nodes[plan.NodeID(plan.KindInstallation, desiredInstallation.Name)]
		recordedInstallation := upPlanner.recordedInstallations[desiredInstallation.Name]
		if isPlanned || !recordedInstallation.IsPresent() || !upPlanner.canPlanInstallation(desiredInstallation) {
			continue
		}
		if desiredInstallation.Bundle.Address != recordedInstallation.Bundle.Address || !maps.Equal(desiredInstallation.Images, recordedInstallation.Bundle.Images) {
			relocatedInstallations = append(relocatedInstallations, desiredInstallation.Name)
		}
	}
	if len(relocatedInstallations) > 0 {
		notes = append(notes, errdefs.Diagnostic{
			Severity: errdefs.SeverityInfo,
			Subject:  input.Stack,
			Summary:  strings.Join(relocatedInstallations, ", ") + ": the address of the bundle changed, but not its content: only the records are updated",
		})
	}

	upPlanner.warnOtherTargets()
	// An installation that leaves nothing on a target is shared by all the targets of the
	// stack. It is not uninstalled while another target has a part of the stack.
	for _, installationName := range slices.Sorted(maps.Keys(upPlanner.recordedInstallations)) {
		desiredInstallation, isDesired := upPlanner.desiredInstallations[installationName]
		isDropped := !isDesired && len(input.Installations) == 0
		if !isDropped && !desiredInstallation.External {
			continue
		}
		if !isRequested(input.Request, installationName) || slices.Contains(input.Installations, installationName) || !input.Records.IsSharedByTargets(installationName) {
			continue
		}
		otherTargets := slices.Sorted(maps.Keys(input.Records.ListInstallationsByOtherTarget()))
		upPlanner.warnings = append(upPlanner.warnings, errdefs.Diagnostic{
			Severity: errdefs.SeverityWarning,
			Subject:  installationName,
			Summary:  "not uninstalled: the bundle creates nothing on the target, and " + strings.Join(otherTargets, " and ") + " still has a part of the stack",
			Detail:   fmt.Sprintf("Installation %s is uninstalled with the last target of the stack, or by a command that names it.", installationName),
		})
	}
	upPlanner.warnUninstalledDependencies()
	upPlanner.warnLostOutputs()

	nodes := upPlanner.sortNodes()
	if len(upPlanner.problems) > 0 {
		// The warnings of the input are returned too: a misspelled parameter may explain
		// why a value is missing.
		return nil, append(upPlanner.problems, input.Warnings...)
	}

	installedVersions := input.Records.ListPresentVersions()
	for _, node := range nodes {
		if node.Kind != plan.KindInstallation {
			continue
		}
		if node.Action == plan.ActionUninstall {
			delete(installedVersions, node.Name)
			continue
		}
		installedVersions[node.Name] = node.Bundle.Version
	}
	pins := map[string]plan.Pin{}
	for _, desiredInstallation := range input.Desired {
		if desiredInstallation.External || desiredInstallation.Ignored {
			continue
		}
		pins[desiredInstallation.Name] = plan.Pin{
			BundleDigest:     desiredInstallation.Bundle.Digest,
			ParametersDigest: DigestParameters(desiredInstallation.Parameters, desiredInstallation.DependencySources),
			SecretNames:      desiredInstallation.SecretNames,
		}
	}
	var serial int64
	if input.Records != nil {
		serial = input.Records.Serial
	}
	return &plan.Plan{
		SchemaVersion: plan.SchemaVersion,
		Stack:         input.Stack,
		Request:       input.Request,
		Serial:        serial,
		Target:        input.Target.String(),
		Nodes:         nodes,
		Versions:      installedVersions,
		Warnings:      upPlanner.warnings,
		Notes:         notes,
		Statuses:      input.Statuses,
		Pins:          pins,
	}, nil
}

// warnOtherTargets says what the stack has on other targets, which this up leaves
// there: when the stack is first installed here, or when it moves here.
func (p *planner) warnOtherTargets() {
	installationsByTarget := p.input.Records.ListInstallationsByOtherTarget()
	for targetName, installationNames := range installationsByTarget {
		isTargetRequested := slices.ContainsFunc(installationNames, func(installationName string) bool {
			return isRequested(p.input.Request, installationName)
		})
		if !isTargetRequested {
			delete(installationsByTarget, targetName)
		}
	}
	if len(installationsByTarget) == 0 {
		return
	}

	isOnThisTarget := false
	for _, recordedInstallation := range p.recordedInstallations {
		if recordedInstallation.IsPresent() && !recordedInstallation.TargetID().IsZero() {
			isOnThisTarget = true
		}
	}
	isMoving := len(installationsByTarget[p.input.PreviousTarget]) > 0
	if isOnThisTarget && !isMoving {
		return
	}

	targetNames := slices.Sorted(maps.Keys(installationsByTarget))
	if isMoving {
		targetNames = []string{p.input.PreviousTarget}
	}
	otherTargets := fmt.Sprintf("%s (%s)", targetNames[0], strings.Join(installationsByTarget[targetNames[0]], ", "))
	if len(targetNames) > 1 {
		otherTargets += fmt.Sprintf(" and %d more", len(targetNames)-1)
	}
	warning := errdefs.Diagnostic{
		Severity: errdefs.SeverityWarning,
		Subject:  p.input.Stack,
		Summary:  fmt.Sprintf("the stack is also installed on %s: only %s will change", otherTargets, p.input.Target),
	}
	if isMoving {
		warning.Detail = "After the install on the new target, the records will no longer contain what stays on the previous one. To remove it, uninstall the stack from the previous target first."
	}
	p.warnings = append(p.warnings, warning)
}
