// Package recovery finds the runs whose nemo was killed, and records how they ended. The
// records may have such a run as pending, or not have it at all: another home started it,
// or Terraform was killed before it saved the records.
package recovery

import (
	"time"

	"github.com/sntns/nemo/internal/bus"
	"github.com/sntns/nemo/internal/inputs"
	"github.com/sntns/nemo/internal/load"
	"github.com/sntns/nemo/internal/operation"
	"github.com/sntns/nemo/internal/planner"
	"github.com/sntns/nemo/internal/runner"
	"github.com/sntns/nemo/internal/store"
	"github.com/sntns/nemo/pkg/driver"
	"github.com/sntns/nemo/pkg/errdefs"
	"github.com/sntns/nemo/pkg/manifest"
	"github.com/sntns/nemo/pkg/records"
)

// Recoverer recovers the runs of a stack on one target.
type Recoverer struct {
	Manifest *manifest.Manifest
	TargetID records.TargetID
	// IsDockerTarget is true if the target is a Docker. A bundle that does
	// not use this Docker leaves nothing on the target.
	IsDockerTarget bool
	Recorder       *store.Recorder
	Runner         runner.Runner
	Events         *bus.Bus
	BundleLoader   load.BundleLoader
	InputResolver  inputs.Resolver
	// OperationBuilder knows the secrets that a run is given in addition to its inputs.
	OperationBuilder operation.Builder
	Now              func() time.Time
}

// RecoveredRuns is what RecoverRuns found.
type RecoveredRuns struct {
	// RunningInstallers are the installers that still run, whoever started them.
	RunningInstallers []planner.RunningInstaller
	// RemovableRunObjects are the run objects to remove once the plan is made. If the
	// plan is refused, they are still there to read.
	RemovableRunObjects []driver.RunReference
	// PreviousRunIDs is, by installation, the last run whose object has to stay: the
	// caller has not saved the records that tell how it ended. The next run follows
	// it.
	PreviousRunIDs map[string]string
	// UnknownInstallations are on the target, and neither the manifest nor the records
	// have them. There is a warning for each one.
	UnknownInstallations []string
	Notes                errdefs.Diagnostics
	Warnings             errdefs.Diagnostics
}
