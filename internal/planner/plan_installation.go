package planner

import (
	"slices"
	"strings"

	"github.com/sntns/nemo/pkg/errdefs"
	"github.com/sntns/nemo/pkg/plan"
	"github.com/sntns/nemo/pkg/records"
	"github.com/sntns/nemo/pkg/status"
)

// planInstallation plans the install or the upgrade of an installation of the
// manifest.
func (p *planner) planInstallation(desiredInstallation DesiredInstallation) {
	for _, runningInstaller := range p.input.RunningInstallers {
		if runningInstaller.Installation == desiredInstallation.Name {
			p.problems = append(p.problems, errdefs.NewErrorDiagnostic(desiredInstallation.Name, errdefs.ErrPrecondition, "%s", runningInstaller.Describe()))
			return
		}
	}
	recordedInstallation := p.recordedInstallations[desiredInstallation.Name]
	if recordedInstallation != nil && recordedInstallation.PendingRun != nil {
		// The run leaves nothing on the target, but its result has to be read on the
		// target that ran the installer.
		pendingRun := recordedInstallation.PendingRun
		isOnOtherTarget := !pendingRun.Target.IsZero() && pendingRun.Target != p.input.Target && !slices.Contains(p.input.PreviousTargets, pendingRun.Target.String())
		if pendingRun.LeavesNothingOnTarget && isOnOtherTarget {
			p.problems = append(p.problems, errdefs.NewErrorDiagnostic(desiredInstallation.Name, errdefs.ErrPrecondition, "the last %s ran on %s and its result was not read yet, but the current target is %s", pendingRun.Action, pendingRun.Target, p.input.Target).
				WithRemedy(errdefs.Remedy{
					Code:   errdefs.RemedyReadRunResult,
					Stack:  p.input.Stack,
					Target: pendingRun.Target.String(),
				}))
			return
		}
	}

	unsupportedReason, unsupportedDetail := CheckInstallerSupport(desiredInstallation.IsBuiltByNemo, desiredInstallation.IsDockerRequired, p.input.Target, p.input.InstallerSupport)
	if unsupportedReason != "" {
		p.problems = append(p.problems, errdefs.NewErrorDiagnostic(desiredInstallation.Name, errdefs.ErrUnsupported, "%s", unsupportedReason).
			WithDetail(unsupportedDetail))
	}
	isPresent := recordedInstallation.IsPresent()
	otherTargets := p.input.Records.ListOtherTargetNames(desiredInstallation.Name)
	if !isPresent && len(otherTargets) > 0 && desiredInstallation.LeavesNothingOnTarget {
		p.problems = append(p.problems, errdefs.NewErrorDiagnostic(desiredInstallation.Name, errdefs.ErrPrecondition, "already installed on %s from another bundle. This bundle creates nothing on the target, so it can be installed only once for the whole stack", strings.Join(otherTargets, " and ")).
			WithDetail("Uninstall the installation on that target first, or give another name to this one."))
	}
	for _, credentialName := range desiredInstallation.MissingCredentials {
		p.problems = append(p.problems, errdefs.NewErrorDiagnostic(desiredInstallation.Name, errdefs.ErrPrecondition, "credential %s is required but was not provided", credentialName).
			WithRemedy(errdefs.Remedy{
				Code:         errdefs.RemedyGiveCredential,
				Installation: desiredInstallation.Name,
				Inputs:       []string{credentialName},
			}))
	}

	nodeID := plan.NodeID(plan.KindInstallation, desiredInstallation.Name)
	mustForceRecreate := slices.Contains(p.input.ForceRecreate, desiredInstallation.Name)

	if SelectUpAction(p.input.Records, desiredInstallation.Name) == plan.ActionInstall {
		cause := plan.Cause{Code: plan.CauseNew}
		formerTargetIndex := slices.IndexFunc(p.input.PreviousTargets, func(targetName string) bool {
			return slices.Contains(otherTargets, targetName)
		})
		if !isPresent && formerTargetIndex >= 0 {
			cause = plan.Cause{
				Code: plan.CauseTargetChanged,
				From: p.input.PreviousTargets[formerTargetIndex],
				To:   p.input.Target.String(),
			}
		}
		if isPresent {
			cause = plan.Cause{
				Code:    plan.CauseLastRunFailed,
				Subject: recordedInstallation.LastAppliedRun.Action,
				To:      string(recordedInstallation.LastAppliedRun.Status),
			}
		}
		p.nodes[nodeID] = &plan.Node{
			ID:               nodeID,
			Kind:             plan.KindInstallation,
			Name:             desiredInstallation.Name,
			Action:           plan.ActionInstall,
			Causes:           []plan.Cause{cause},
			Bundle:           &desiredInstallation.Bundle,
			ParametersDigest: DigestParameters(desiredInstallation.Parameters, desiredInstallation.DependencySources),
			ForceRecreate:    mustForceRecreate,
		}
		return
	}

	var causes []plan.Cause
	if recordedInstallation.LastAppliedRun.Status != records.Succeeded {
		causes = append(causes, plan.Cause{
			Code:    plan.CauseLastRunFailed,
			Subject: recordedInstallation.LastAppliedRun.Action,
			To:      string(recordedInstallation.LastAppliedRun.Status),
		})
	}
	causes = append(causes, listChangeCauses(desiredInstallation, recordedInstallation)...)
	if mustForceRecreate {
		causes = append(causes, plan.Cause{Code: plan.CauseForceRecreate})
	}
	if len(causes) == 0 && p.input.Policy == plan.PolicyConverge {
		causes = append(causes, plan.Cause{Code: plan.CauseConverge})
	}
	if len(causes) == 0 && p.input.Policy == plan.PolicyOnChange {
		currentStatus, isChecked := p.input.Statuses[desiredInstallation.Name]
		if isChecked && currentStatus.State.IsDrifted() {
			causes = append(causes, plan.Cause{
				Code: plan.CauseStatusDrifted,
				To:   currentStatus.String(),
			})
		} else if isChecked && currentStatus.State != status.Ready {
			p.warnings = append(p.warnings, errdefs.Diagnostic{
				Severity: errdefs.SeverityWarning,
				Subject:  desiredInstallation.Name,
				Summary:  currentStatus.String(),
			})
		}
	}
	if len(causes) == 0 {
		return
	}
	p.nodes[nodeID] = &plan.Node{
		ID:               nodeID,
		Kind:             plan.KindInstallation,
		Name:             desiredInstallation.Name,
		Action:           plan.ActionUpgrade,
		Causes:           causes,
		Bundle:           &desiredInstallation.Bundle,
		ParametersDigest: DigestParameters(desiredInstallation.Parameters, desiredInstallation.DependencySources),
		ForceRecreate:    mustForceRecreate,
	}
}
