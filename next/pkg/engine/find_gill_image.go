package engine

import (
	"maps"
	"slices"

	"github.com/sntns/nemo/next/internal/load"
	"github.com/sntns/nemo/next/pkg/records"
)

// findGillImage returns the image of an installer that nemo built, of any
// installation of the records: one that is uninstalled may have left volumes.
func findGillImage(stackRecords *records.StackRecords) string {
	if stackRecords == nil {
		return ""
	}
	for _, installationName := range slices.Sorted(maps.Keys(stackRecords.Installations)) {
		bundle, err := load.LoadRecordedBundle(stackRecords, stackRecords.Installations[installationName].Bundle)
		if err != nil {
			continue // the plan refuses it if it needs it; another bundle may have the image
		}
		if bundle.IsBuiltByNemo() {
			return bundle.InstallerImage()
		}
	}
	return ""
}
