package engine

import (
	"maps"
	"slices"
	"strings"

	"github.com/sntns/nemo/next/internal/load"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/records"
)

// checkAction refuses an action that the bundle of the installation does not declare,
// one that needs an installation if there is none, and the inputs of the command that
// the bundle does not take.
func (s *stackSession) checkAction(connection targetConnection, stackRecords *records.StackRecords, installation load.Installation, action string) error {
	installationName := installation.ManifestInstallation.Name
	bundle := installation.Bundle
	if records.IsBuiltInAction(action) {
		return errdefs.Errorf(errdefs.ErrInvalid, "the action %s cannot be invoked: nemo runs it to install, upgrade or uninstall", action)
	}
	declaredAction, isDeclared := bundle.Document.Actions[action]
	if !isDeclared {
		declaredActions := "none"
		if len(bundle.Document.Actions) > 0 {
			declaredActions = strings.Join(slices.Sorted(maps.Keys(bundle.Document.Actions)), ", ")
		}
		return errdefs.Errorf(errdefs.ErrNotFound, "%s: bundle %s does not declare the action %s (declared actions: %s)", installationName, bundle.Reference(), action, declaredActions)
	}

	needsInstallation := !declaredAction.Stateless || declaredAction.Modifies
	if needsInstallation && !isPresent(stackRecords, installationName) {
		otherTargets := stackRecords.ListOtherTargetNames(installationName)
		if len(otherTargets) > 0 {
			return errdefs.Errorf(errdefs.ErrPrecondition, "%s is installed on %s, but the current target is %s", installationName, strings.Join(otherTargets, " and "), connection.targetID)
		}
		return errdefs.Errorf(errdefs.ErrPrecondition, "%s is not installed, and the action %s only runs on an installed bundle", installationName, action)
	}

	inputResolver := s.newInputResolver(connection)
	bundles := map[string]load.RenderedBundle{installationName: bundle}
	problems := inputResolver.CheckCallerParameters(stackRecords, []string{installationName}, bundles)
	problems = append(problems, inputResolver.CheckCallerCredentials(stackRecords, []string{installationName}, bundles)...)
	return problems.Err()
}
