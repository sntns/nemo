package planner

import (
	"fmt"
	"slices"

	"github.com/sntns/nemo/pkg/errdefs"
	"github.com/sntns/nemo/pkg/plan"
)

// planUninstall plans the uninstall of an installation, with its recorded bundle.
func (p *planner) planUninstall(installationName string, cause plan.Cause) {
	for _, runningInstaller := range p.input.RunningInstallers {
		if runningInstaller.Installation == installationName {
			p.problems = append(p.problems, errdefs.NewErrorDiagnostic(installationName, errdefs.ErrPrecondition, "%s", runningInstaller.Describe()))
			return
		}
	}
	recordedInstallation := p.recordedInstallations[installationName]
	if recordedInstallation.PendingRun != nil {
		// The run leaves nothing on the target, but its result has to be read on the
		// target that ran the installer.
		pendingRun := recordedInstallation.PendingRun
		isOnOtherTarget := !pendingRun.Target.IsZero() && pendingRun.Target != p.input.Target && !slices.Contains(p.input.PreviousTargets, pendingRun.Target.String())
		if pendingRun.LeavesNothingOnTarget && isOnOtherTarget {
			p.problems = append(p.problems, errdefs.NewErrorDiagnostic(installationName, errdefs.ErrPrecondition, "the last %s ran on %s and its result was not read yet, but the current target is %s", pendingRun.Action, pendingRun.Target, p.input.Target).
				WithRemedy(errdefs.Remedy{
					Code:   errdefs.RemedyReadRunResult,
					Stack:  p.input.Stack,
					Target: pendingRun.Target.String(),
				}))
			return
		}
	}

	uninstallInput := p.input.Uninstalls[installationName]
	for _, credentialName := range uninstallInput.MissingInputs.Credentials {
		p.problems = append(p.problems, errdefs.NewErrorDiagnostic(installationName, errdefs.ErrPrecondition, "credential %s is required to uninstall but was not provided", credentialName).
			WithDetail(fmt.Sprintf("The records do not contain credentials, and credential %s is not in %s.", credentialName, p.input.ManifestName)).
			WithRemedy(errdefs.Remedy{
				Code:         errdefs.RemedyGiveCredentialAgain,
				Installation: installationName,
				Inputs:       []string{credentialName},
			}))
	}
	for _, parameterName := range uninstallInput.MissingInputs.Parameters {
		p.problems = append(p.problems, errdefs.NewErrorDiagnostic(installationName, errdefs.ErrPrecondition, "parameter %s is required to uninstall but was not provided", parameterName).
			WithDetail(fmt.Sprintf("The records do not contain the value of parameter %s.", parameterName)).
			WithRemedy(errdefs.Remedy{
				Code:         errdefs.RemedyGiveParameterAgain,
				Installation: installationName,
				Inputs:       []string{parameterName},
			}))
	}

	nodeID := plan.NodeID(plan.KindInstallation, installationName)
	p.nodes[nodeID] = &plan.Node{
		ID:     nodeID,
		Kind:   plan.KindInstallation,
		Name:   installationName,
		Action: plan.ActionUninstall,
		Causes: []plan.Cause{cause},
		Bundle: &plan.BundleRef{
			Address:    recordedInstallation.Bundle.Address,
			Repository: recordedInstallation.Bundle.Repository,
			Version:    recordedInstallation.Bundle.Version,
			Digest:     recordedInstallation.Bundle.Digest,
		},
		ParametersDigest: uninstallInput.ParametersDigest,
	}
}
