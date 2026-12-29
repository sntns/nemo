package engine

import (
	"context"

	"github.com/sntns/nemo/internal/planner"
	"github.com/sntns/nemo/pkg/orchestrator"
	"github.com/sntns/nemo/pkg/records"
	"github.com/sntns/nemo/pkg/target"
)

// targetConnection is a target that nemo has connected to. It is empty for a stack
// that needs no target. The phases of a command take it as an argument, so none can
// run before the target was connected.
type targetConnection struct {
	orchestrator orchestrator.Orchestrator
	targetID     records.TargetID
	// address is empty if the orchestrator does not say it.
	address target.Address
	// getAccess returns what an installer needs to reach the target. It asks the target
	// only once.
	getAccess func() (target.Access, error)
	// These are nil if the target does not have them.
	networkManager orchestrator.NetworkManager
	volumeManager  orchestrator.VolumeManager
	serviceReader  orchestrator.ServiceReader
	imageRemover   orchestrator.ImageRemover
	imageLoader    orchestrator.ImageLoader
}

// isDocker returns true if the target is a Docker engine.
func (c targetConnection) isDocker() bool {
	return c.orchestrator != nil && c.orchestrator.Capabilities().HasDocker
}

// installerSupport returns which installers the target takes.
func (c targetConnection) installerSupport() planner.InstallerSupport {
	return planner.InstallerSupport{
		BuiltByNemo: c.networkManager != nil && c.volumeManager != nil,
		Docker:      c.isDocker(),
	}
}

// listServices returns the services of the stack, or none if the target does not show
// them.
func (c targetConnection) listServices(ctx context.Context) ([]orchestrator.Service, error) {
	if c.serviceReader == nil {
		return nil, nil
	}
	return c.serviceReader.ListServices(ctx)
}
