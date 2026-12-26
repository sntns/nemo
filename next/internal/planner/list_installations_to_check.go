package planner

import (
	"github.com/sntns/nemo/next/pkg/plan"
	"github.com/sntns/nemo/next/pkg/records"
)

// ListInstallationsToCheck returns the installations whose status a plan under
// PolicyOnChange asks for: nothing else says that they have to run.
func ListInstallationsToCheck(desiredInstallations []DesiredInstallation, stackRecords *records.StackRecords) []string {
	var installationNames []string
	for _, desiredInstallation := range desiredInstallations {
		if desiredInstallation.External || desiredInstallation.Ignored || SelectUpAction(stackRecords, desiredInstallation.Name) != plan.ActionUpgrade {
			continue
		}
		recordedInstallation := stackRecords.Installations[desiredInstallation.Name]
		if recordedInstallation.LastAppliedRun.Status != records.Succeeded || !recordedInstallation.Bundle.HasStatusAction {
			continue
		}
		if len(listChangeCauses(desiredInstallation, recordedInstallation)) == 0 {
			installationNames = append(installationNames, desiredInstallation.Name)
		}
	}
	return installationNames
}
