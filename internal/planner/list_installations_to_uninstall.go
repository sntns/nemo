package planner

import (
	"maps"
	"slices"

	"github.com/sntns/nemo/pkg/plan"
	"github.com/sntns/nemo/pkg/records"
)

// InstallationToUninstall is an installation that an up uninstalls, and why.
type InstallationToUninstall struct {
	Name  string
	Cause plan.Cause
}

// ListInstallationsToUninstallForUp returns the installations that an up
// uninstalls: those that became external and, if the up is for the whole stack,
// those that the manifest does not list any more. An installation that several
// targets share is uninstalled with the last of these targets, or by a command that names
// it.
func ListInstallationsToUninstallForUp(request plan.Request, manifestName string, desiredInstallations []DesiredInstallation, stackRecords *records.StackRecords) []InstallationToUninstall {
	if stackRecords == nil {
		return nil
	}
	desiredByName := map[string]DesiredInstallation{}
	for _, desiredInstallation := range desiredInstallations {
		desiredByName[desiredInstallation.Name] = desiredInstallation
	}

	var installationsToUninstall []InstallationToUninstall
	for _, installationName := range slices.Sorted(maps.Keys(stackRecords.Installations)) {
		recordedInstallation := stackRecords.Installations[installationName]
		if !recordedInstallation.IsPresent() || !isRequested(request, installationName) {
			continue
		}
		if len(stackRecords.ListTargetsThatShare(installationName, request.PreviousTargets)) > 0 && !slices.Contains(request.Installations, installationName) {
			continue
		}

		desiredInstallation, isDesired := desiredByName[installationName]
		if isDesired && desiredInstallation.External {
			installationsToUninstall = append(installationsToUninstall, InstallationToUninstall{
				Name: installationName,
				Cause: plan.Cause{
					Code:    plan.CauseBecameExternal,
					Subject: installationName,
				},
			})
		}
		if !isDesired && len(request.Installations) == 0 {
			installationsToUninstall = append(installationsToUninstall, InstallationToUninstall{
				Name: installationName,
				Cause: plan.Cause{
					Code:    plan.CauseRemovedFromManifest,
					Subject: manifestName,
					From:    recordedInstallation.Bundle.Repository + " " + recordedInstallation.Bundle.Version,
				},
			})
		}
	}
	return installationsToUninstall
}

// ListInstallationsToUninstallForDown returns the installations that a down
// uninstalls. An installation that several targets share is uninstalled with the last of
// these targets, or by a command that names it.
func ListInstallationsToUninstallForDown(request plan.Request, stackRecords *records.StackRecords) []string {
	if stackRecords == nil {
		return nil
	}
	var installationNames []string
	for _, installationName := range slices.Sorted(maps.Keys(stackRecords.Installations)) {
		if !stackRecords.Installations[installationName].IsPresent() || !isRequested(request, installationName) {
			continue
		}
		if len(stackRecords.ListTargetsThatShare(installationName, request.PreviousTargets)) > 0 && !slices.Contains(request.Installations, installationName) {
			continue
		}
		installationNames = append(installationNames, installationName)
	}
	return installationNames
}
