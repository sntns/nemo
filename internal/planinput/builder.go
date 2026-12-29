// Package planinput reads what a plan is made from in addition to the records: the inputs
// of the installations, the bundles to uninstall, and what the target has. It
// changes nothing.
package planinput

import (
	"github.com/sntns/nemo/internal/images"
	"github.com/sntns/nemo/internal/inputs"
	"github.com/sntns/nemo/internal/load"
	"github.com/sntns/nemo/internal/planner"
	"github.com/sntns/nemo/pkg/errdefs"
	"github.com/sntns/nemo/pkg/event"
	"github.com/sntns/nemo/pkg/installer"
	"github.com/sntns/nemo/pkg/manifest"
	"github.com/sntns/nemo/pkg/orchestrator"
	"github.com/sntns/nemo/pkg/records"
	"github.com/sntns/nemo/pkg/target"
)

// Builder builds the input of the planner, for an up or for a down.
type Builder struct {
	Manifest *manifest.Manifest
	// TargetID is empty for a stack that needs no target.
	TargetID records.TargetID
	// Address is empty if it is not known.
	Address          target.Address
	InstallerSupport planner.InstallerSupport
	// NetworkManager and VolumeManager are nil if nemo creates no network and no volume on
	// the target, and ImageRemover if it removes no image there.
	NetworkManager orchestrator.NetworkManager
	VolumeManager  orchestrator.VolumeManager
	ImageRemover   orchestrator.ImageRemover
	ImageLoader    images.Loader
	// ProjectValidators check what gill would deploy.
	ProjectValidators installer.ProjectValidators
	BundleLoader      load.BundleLoader
	InputResolver     inputs.Resolver
	Events            event.Sink

	// InstallationsWithServices are the installations that have services on the
	// target, when the records say that none is installed.
	InstallationsWithServices []string
	// ServicesWithoutInstallation are the services of the stack that belong to no
	// installation: nemo 0.21 or earlier installed them.
	ServicesWithoutInstallation []string
	// RunningInstallers, Notes and Warnings are what the recovery of the runs found.
	RunningInstallers []planner.RunningInstaller
	Notes             errdefs.Diagnostics
	Warnings          errdefs.Diagnostics
}
