package engine

import (
	"maps"
	"slices"
	"strings"

	"github.com/sntns/nemo/next/internal/planner"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/orchestrator"
	"github.com/sntns/nemo/next/pkg/records"
)

// checkStackIsNew refuses to create a stack that already exists: in its records, by an
// installer that runs, or by its services.
func (s *stackSession) checkStackIsNew(stackRecords *records.StackRecords, runningInstallers []planner.RunningInstaller, services []orchestrator.Service) error {
	existingInstallations := slices.Collect(maps.Keys(stackRecords.ListPresentVersions()))
	for _, runningInstaller := range runningInstallers {
		existingInstallations = append(existingInstallations, runningInstaller.Installation)
	}
	existingInstallations = append(existingInstallations, listServiceInstallations(services)...)
	if len(existingInstallations) == 0 {
		return nil
	}
	slices.Sort(existingInstallations)
	existingInstallations = slices.Compact(existingInstallations)
	return errdefs.Diagnostics{
		errdefs.NewErrorDiagnostic(s.manifest.Name, errdefs.ErrAlreadyExists, "the stack already exists, with %s", strings.Join(existingInstallations, ", ")),
	}
}
