package engine

import (
	"maps"
	"slices"

	"github.com/sntns/nemo/next/internal/load"
	"github.com/sntns/nemo/next/pkg/plan"
	"github.com/sntns/nemo/next/pkg/records"
)

// mustConnectTarget returns true if something of the stack needs the target. subject is
// then what needs it, the first of these:
//   - an installation of the manifest whose bundle accesses the target;
//   - a recorded installation whose last run was on a target, and has no recorded end;
//   - a recorded installation whose bundle accesses the target, or cannot be read. It is
//     installed, or it may have left something: objects that it used, or volumes and
//     images that the command removes;
//   - the stack, if the records have it on other targets too: only the target says which
//     part of them to read.
func (s *stackSession) mustConnectTarget(request plan.Request, stackRecords *records.StackRecords, manifestBundles load.ManifestBundles) (subject string, mustConnect bool) {
	for _, installationName := range slices.Sorted(maps.Keys(manifestBundles.Bundles)) {
		if manifestBundles.Bundles[installationName].MustAccessTarget() {
			return installationName, true
		}
	}
	if stackRecords == nil {
		return "", false
	}

	for _, installationName := range slices.Sorted(maps.Keys(stackRecords.Installations)) {
		recordedInstallation := stackRecords.Installations[installationName]
		if recordedInstallation.PendingRun != nil && !recordedInstallation.PendingRun.Target.IsZero() {
			return installationName, true
		}
		mayHaveLeftObjects := len(recordedInstallation.Inputs.ObjectIDs) > 0 || request.RemoveVolumes || request.RemoveImages
		if !recordedInstallation.IsPresent() && !mayHaveLeftObjects {
			continue
		}
		if recordedInstallation.Bundle.Digest == "" {
			continue
		}
		bundle, err := load.LoadRecordedBundle(stackRecords, recordedInstallation.Bundle)
		if err != nil {
			return installationName, true // nothing says that this bundle does not access the target
		}
		if bundle.MustAccessTarget() {
			return installationName, true
		}
	}

	if s.orchestrator != nil && len(stackRecords.OtherTargets) > 0 {
		return s.manifest.Name, true
	}
	return "", false
}
