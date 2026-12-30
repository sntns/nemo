package planner

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/sntns/nemo/pkg/errdefs"
	"github.com/sntns/nemo/pkg/plan"
)

// PlanDown plans a down. Its error is errdefs.Diagnostics, with everything that is
// wrong.
func PlanDown(input Input) (*plan.Plan, error) {
	// Without these two checks, the plan would say that the stack is down while its
	// services run.
	if len(input.ServicesWithoutInstallation) > 0 {
		return nil, errdefs.Diagnostics{newServicesWithoutInstallationError(input)}
	}
	if len(input.InstallationsWithServices) > 0 {
		return nil, errdefs.Diagnostics{
			errdefs.NewErrorDiagnostic(input.Stack, errdefs.ErrPrecondition, "no installation is recorded here, but services of %s are running on %s", strings.Join(input.InstallationsWithServices, ", "), input.Target).
				WithRemedy(errdefs.Remedy{Code: errdefs.RemedyFindRecords}),
		}
	}
	downPlanner := newPlanner(input)

	for _, installationName := range input.Installations {
		recordedInstallation := downPlanner.recordedInstallations[installationName]
		isNeverInstalled := recordedInstallation != nil && recordedInstallation.LastAppliedRun.Action == ""
		if recordedInstallation.IsPresent() || isNeverInstalled {
			continue
		}
		problem := errdefs.NewErrorDiagnostic(installationName, errdefs.ErrInvalid, "installation %s not found in the records", installationName)
		if targetNames := downPlanner.listTargetsWithInstallation(installationName); len(targetNames) > 0 {
			problem = errdefs.NewErrorDiagnostic(installationName, errdefs.ErrInvalid, "installation %s is not on %s: it is on %s", installationName, input.Target, strings.Join(targetNames, " and "))
		}
		downPlanner.problems = append(downPlanner.problems, problem)
	}

	if input.Records != nil {
		for _, installationName := range ListInstallationsToUninstallForDown(input.Request, input.Records) {
			downPlanner.planUninstall(installationName, plan.Cause{Code: plan.CauseRequested})
		}
		downPlanner.planImageLoads()
		downPlanner.planNetworkRemovals()
		downPlanner.planVolumeRemovals()
		downPlanner.planImageRemovals()
		downPlanner.orderDownNodes()
		downPlanner.checkUninstallSources()
	}

	installedVersions := input.Records.ListPresentVersions()
	if len(downPlanner.nodes) == 0 && len(downPlanner.problems) == 0 && len(installedVersions) == 0 {
		reason := "no installation of the stack is installed"
		if input.Records == nil || input.Records.Serial == 0 {
			reason = "the stack has no records"
		}
		downPlanner.warnings = append(downPlanner.warnings, errdefs.Diagnostic{
			Severity: errdefs.SeverityWarning,
			Subject:  input.Stack,
			Summary:  fmt.Sprintf("%s: nothing to uninstall", reason),
		})
		// The address in the manifest may have changed since the last up.
		downPlanner.warnOtherTargets()
	}
	// An installation that leaves nothing on a target is shared by all the targets of the
	// stack. It is not uninstalled while another target has a part of the stack, unless the
	// caller left this target.
	for _, installationName := range slices.Sorted(maps.Keys(downPlanner.recordedInstallations)) {
		if !isRequested(input.Request, installationName) || slices.Contains(input.Installations, installationName) {
			continue
		}
		otherTargets := input.Records.ListTargetsThatShare(installationName, input.PreviousTargets)
		if len(otherTargets) == 0 {
			continue
		}
		downPlanner.warnings = append(downPlanner.warnings, errdefs.Diagnostic{
			Severity: errdefs.SeverityWarning,
			Subject:  installationName,
			Summary:  "not uninstalled: the bundle creates nothing on the target, and " + strings.Join(otherTargets, " and ") + " still has a part of the stack",
			Detail:   fmt.Sprintf("Installation %s is uninstalled with the last target of the stack, or by a command that names it.", installationName),
		})
	}
	downPlanner.warnUninstalledDependencies()
	downPlanner.warnLostOutputs()

	nodes := downPlanner.sortNodes()
	if len(downPlanner.problems) > 0 {
		// The warnings of the input are returned too: a misspelled parameter may explain
		// why a value is missing.
		return nil, append(downPlanner.problems, input.Warnings...)
	}

	for _, node := range nodes {
		if node.Kind == plan.KindInstallation {
			delete(installedVersions, node.Name)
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
		Warnings:      downPlanner.warnings,
		Notes:         slices.Clone(input.Notes),
	}, nil
}

// newServicesWithoutInstallationError refuses a stack that nemo 0.21 or earlier installed.
func newServicesWithoutInstallationError(input Input) errdefs.Diagnostic {
	return errdefs.NewErrorDiagnostic(input.Stack, errdefs.ErrPrecondition, "services %s of the stack are on %s, but this version of nemo did not install them. If nemo 0.21 or earlier did, first run nemo down with that version. Otherwise, remove them", strings.Join(input.ServicesWithoutInstallation, ", "), input.Target)
}
