package planner

import (
	"github.com/sntns/nemo/next/pkg/plan"
	"github.com/sntns/nemo/next/pkg/records"
)

// SelectUpAction returns what an up runs for an installation: an upgrade if the
// records say that it is installed on this target, else an install.
func SelectUpAction(stackRecords *records.StackRecords, installationName string) plan.Action {
	if stackRecords == nil {
		return plan.ActionInstall
	}
	recordedInstallation := stackRecords.Installations[installationName]
	if recordedInstallation.IsPresent() && recordedInstallation.Installed {
		return plan.ActionUpgrade
	}
	return plan.ActionInstall
}
