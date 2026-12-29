package engine

import (
	"cmp"
	"slices"

	"github.com/sntns/nemo/internal/apply"
	"github.com/sntns/nemo/internal/images"
	"github.com/sntns/nemo/internal/inputs"
	"github.com/sntns/nemo/internal/load"
	"github.com/sntns/nemo/internal/operation"
	"github.com/sntns/nemo/internal/planinput"
	"github.com/sntns/nemo/internal/recovery"
	"github.com/sntns/nemo/internal/runner"
	"github.com/sntns/nemo/internal/statuses"
	"github.com/sntns/nemo/internal/store"
	"github.com/sntns/nemo/pkg/orchestrator"
)

// The phases of a command are packages of internal. The functions of this file build
// each phase from the session and from the target.

func (s *stackSession) installersRunOutsideTarget() bool {
	return s.driver != nil && s.driver.Capabilities().RunsOutsideTarget
}

func (s *stackSession) newBundleLoader() load.BundleLoader {
	return load.BundleLoader{
		Manifest:                   s.manifest,
		CallerInputs:               s.callerInputs,
		Source:                     s.engine.bundleSource,
		Renderer:                   s.engine.renderer,
		Events:                     s.events,
		Digests:                    nil, // set only to apply a reviewed plan
		InstallersRunOutsideTarget: s.installersRunOutsideTarget(),
	}
}

func (s *stackSession) newImageLoader(connection targetConnection) images.Loader {
	return images.Loader{
		TargetImageLoader:          connection.imageLoader,
		BundleSource:               s.engine.bundleSource,
		InstallersRunOutsideTarget: s.installersRunOutsideTarget(),
	}
}

func (s *stackSession) newInputResolver(connection targetConnection) inputs.Resolver {
	return inputs.Resolver{
		Manifest:     s.manifest,
		CallerInputs: s.callerInputs,
		TargetID:     connection.targetID,
		Sources:      s.valueStore,
	}
}

func (s *stackSession) newRunner() runner.Runner {
	return runner.Runner{
		Driver:          s.driver,
		Events:          s.events,
		Slots:           s.engine.slots,
		DeadlineSetting: "installer.deadline",
	}
}

// newOperationBuilder returns the builder of the operations. previousRunIDs comes
// from the recovery: the next run that modifies an installation follows this run.
func (s *stackSession) newOperationBuilder(connection targetConnection, previousRunIDs map[string]string) operation.Builder {
	return operation.Builder{
		Manifest:       s.manifest,
		TargetID:       connection.targetID,
		Events:         s.events,
		Access:         connection.getAccess,
		ImageLoader:    s.newImageLoader(connection),
		Keychain:       s.engine.plugins.Keychain,
		NewRunID:       s.engine.newRunID,
		PreviousRunIDs: previousRunIDs,
	}
}

func (s *stackSession) newRecoverer(connection targetConnection, bundleLoader load.BundleLoader, recorder *store.Recorder) recovery.Recoverer {
	return recovery.Recoverer{
		Manifest:         s.manifest,
		TargetID:         connection.targetID,
		IsDockerTarget:   connection.isDocker(),
		Recorder:         recorder,
		Runner:           s.newRunner(),
		Events:           s.events,
		BundleLoader:     bundleLoader,
		InputResolver:    s.newInputResolver(connection),
		OperationBuilder: s.newOperationBuilder(connection, nil),
		Now:              s.engine.now,
	}
}

func (s *stackSession) newPlanInputBuilder(connection targetConnection, bundleLoader load.BundleLoader, recoveredRuns recovery.RecoveredRuns, services []orchestrator.Service) planinput.Builder {
	return planinput.Builder{
		Manifest:                    s.manifest,
		TargetID:                    connection.targetID,
		Address:                     connection.address,
		InstallerSupport:            connection.installerSupport(),
		NetworkManager:              connection.networkManager,
		VolumeManager:               connection.volumeManager,
		ImageRemover:                connection.imageRemover,
		ImageLoader:                 s.newImageLoader(connection),
		ProjectValidators:           s.engine.plugins.ProjectValidators,
		BundleLoader:                bundleLoader,
		InputResolver:               s.newInputResolver(connection),
		Events:                      s.events,
		InstallationsWithServices:   listInstallationsWithServices(services),
		ServicesWithoutInstallation: listServicesWithoutInstallation(services),
		RunningInstallers:           recoveredRuns.RunningInstallers,
		Notes:                       recoveredRuns.Notes,
		Warnings:                    recoveredRuns.Warnings,
	}
}

func (s *stackSession) newStatusReader(connection targetConnection) statuses.Reader {
	return statuses.Reader{
		InputResolver:    s.newInputResolver(connection),
		OperationBuilder: s.newOperationBuilder(connection, nil),
		Runner:           s.newRunner(),
		Events:           s.events,
		ReadPrintedLines: nil, // only GetStatus sets it
	}
}

func (s *stackSession) newApplier(connection targetConnection, recorder *store.Recorder, previousRunIDs map[string]string) apply.Applier {
	return apply.Applier{
		TargetID:         connection.targetID,
		Address:          connection.address,
		IsDockerTarget:   connection.isDocker(),
		NetworkManager:   connection.networkManager,
		VolumeManager:    connection.volumeManager,
		ImageRemover:     connection.imageRemover,
		ImageLoader:      s.newImageLoader(connection),
		Recorder:         recorder,
		Runner:           s.newRunner(),
		Events:           s.events,
		InputResolver:    s.newInputResolver(connection),
		OperationBuilder: s.newOperationBuilder(connection, previousRunIDs),
		MaxParallelLoads: cap(s.engine.slots),
		User:             s.engine.user,
		Now:              s.engine.now,
	}
}

// listServiceInstallations returns the names of the installations that have these
// services. For a service without an installation, it returns the name of the service.
func listServiceInstallations(services []orchestrator.Service) []string {
	var installationNames []string
	for _, service := range services {
		installationNames = append(installationNames, cmp.Or(service.Installation, service.Name))
	}
	slices.Sort(installationNames)
	return slices.Compact(installationNames)
}

// listInstallationsWithServices returns the names of the installations that have these
// services.
func listInstallationsWithServices(services []orchestrator.Service) []string {
	var installationNames []string
	for _, service := range services {
		if service.Installation != "" {
			installationNames = append(installationNames, service.Installation)
		}
	}
	slices.Sort(installationNames)
	return slices.Compact(installationNames)
}

// listServicesWithoutInstallation returns the names of the services that belong to no
// installation.
func listServicesWithoutInstallation(services []orchestrator.Service) []string {
	var serviceNames []string
	for _, service := range services {
		if service.Installation == "" {
			serviceNames = append(serviceNames, service.Name)
		}
	}
	slices.Sort(serviceNames)
	return slices.Compact(serviceNames)
}
