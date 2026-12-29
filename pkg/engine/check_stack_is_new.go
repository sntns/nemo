package engine

import (
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/sntns/nemo/internal/load"
	"github.com/sntns/nemo/internal/recovery"
	"github.com/sntns/nemo/pkg/errdefs"
	"github.com/sntns/nemo/pkg/event"
	"github.com/sntns/nemo/pkg/manifest"
	"github.com/sntns/nemo/pkg/orchestrator"
	"github.com/sntns/nemo/pkg/records"
)

// CheckStackIsNew returns errdefs.ErrAlreadyExists if an up with CreateOnly would refuse
// the stack. It writes nothing, and only needs the name, the target, the installer and the
// records of the manifest.
func (e *Engine) CheckStackIsNew(ctx context.Context, stack Stack) (err error) {
	defer sanitizeError(&err)

	// Open the stack
	session, err := e.openSession(stack, "plan", event.Discard, manifest.CallerInputs{})
	if err != nil {
		return err
	}
	defer func() { session.close(err) }()
	if err := session.openDriver(); err != nil {
		return err
	}
	stackRecords, err := session.recordsStore.Load(ctx)
	if err != nil {
		return err
	}

	// Connect the target, and select its part of the records
	connection := targetConnection{}
	if session.orchestrator != nil {
		connection, err = session.connectTarget(ctx, stack.Manifest.Name)
		if err != nil {
			return err
		}
	}
	// SelectTarget does nothing without records.
	stackRecords.SelectTarget(connection.targetID)

	// Read what runs on the target
	stackRecords, recoveredRuns, err := session.recoverRunsWithoutLock(ctx, connection, session.newBundleLoader(), stackRecords, load.ManifestBundles{})
	if err != nil {
		return err
	}
	services, err := connection.listServices(ctx)
	if err != nil {
		return err
	}
	return session.checkStackIsNew(stackRecords, recoveredRuns, services)
}

// checkStackIsNew refuses to create a stack that already exists: in its records, by an
// installer that runs, or by its services.
func (s *stackSession) checkStackIsNew(stackRecords *records.StackRecords, recoveredRuns recovery.RecoveredRuns, services []orchestrator.Service) error {
	existingInstallations := slices.Collect(maps.Keys(stackRecords.ListPresentVersions()))
	for _, runningInstaller := range recoveredRuns.RunningInstallers {
		existingInstallations = append(existingInstallations, runningInstaller.Installation)
	}
	existingInstallations = append(existingInstallations, recoveredRuns.UnknownInstallations...)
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
