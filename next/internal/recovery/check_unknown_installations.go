package recovery

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/records"
)

// checkUnknownInstallations checks the installations that neither the manifest nor the
// records have, from their run objects:
//   - if the last run uninstalled the installation, nothing is left of it, and its run
//     objects are returned, to be removed;
//   - if not, there is a warning. The run objects stay: nothing else says that the
//     installation is there.
func (r Recoverer) checkUnknownInstallations(ctx context.Context, unknownRunObjects map[string][]driver.RunObject) ([]driver.RunReference, errdefs.Diagnostics, error) {
	var removableRunObjects []driver.RunReference
	var warnings errdefs.Diagnostics
	for _, installationName := range slices.Sorted(maps.Keys(unknownRunObjects)) {
		runObjects := unknownRunObjects[installationName]
		lastRunObject := runObjects[len(runObjects)-1]

		isUninstalled := false
		if lastRunObject.Action == records.ActionUninstall {
			exit, err := r.Runner.Driver.Wait(ctx, lastRunObject.RunReference, nil)
			isRunObjectGone := errdefs.IsNotFound(err)
			if err != nil && !isRunObjectGone {
				return nil, nil, err
			}
			isUninstalled = !isRunObjectGone && exit.Code == 0
		}
		if isUninstalled {
			for _, runObject := range runObjects {
				removableRunObjects = append(removableRunObjects, runObject.RunReference)
			}
			continue
		}

		warnings = append(warnings, errdefs.Diagnostic{
			Severity: errdefs.SeverityWarning,
			Subject:  installationName,
			Summary:  fmt.Sprintf("run %s (%s) ended on this target, but neither %s nor the records contain installation %s: add it to the manifest, or remove %s from the target", lastRunObject.RunID, lastRunObject.Action, r.Manifest.DisplayName(), installationName, lastRunObject.Name),
		})
	}
	return removableRunObjects, warnings, nil
}
