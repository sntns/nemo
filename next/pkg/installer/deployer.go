// Package installer is what gill runs in the container of an installer. gill
// reads the action that CNAB gives it, renders the compose project of the
// bundle, and deploys it on the target with a Deployer.
package installer

import (
	"context"
	"fmt"

	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/plugin"
	"github.com/sntns/nemo/next/pkg/status"
)

// Deployer deploys one installation on a target. Everything that it
// creates, networks and volumes included, has the labels of the stack and of
// the installation. It finds its objects again by these labels, and nemo does
// not touch them. It remembers nothing between two calls: each call receives
// the whole project.
//
// It emits an event at the end of the step of each service, job and object. The
// status is Done if it changed something on the target, and Unchanged if not.
// RunOperation reads these events to know whether the action changed anything.
type Deployer interface {
	// Validate returns an error that lists what the target cannot do in the
	// project. It does not connect to the target.
	Validate(project *Project) error
	// Install brings the target to the state of the project, for an install and
	// for an upgrade. It creates what is missing, updates what is different,
	// removes what the project does not have any more, and runs the jobs again.
	// It also puts a service back on a network that it lost, because nemo may
	// have created that network again.
	Install(ctx context.Context, project *Project) error
	// Uninstall removes what the installation created, except its volumes and its
	// images. nemo removes them if the user asks for it.
	Uninstall(ctx context.Context, project *Project) error
	// Status returns the report for the action io.cnab.status, with a component
	// for each service and each job. It changes nothing.
	Status(ctx context.Context, project *Project) (status.Report, error)
	// Close closes the connection. The services keep running.
	Close() error
}

// Config is what a Deployer is opened with. It does not say how to reach the
// target: that is in the environment and in the files of the container.
type Config struct {
	// Events receives a step for each service, job and object. If it is nil, the
	// events are discarded.
	Events event.Sink
}

// Factories opens the Deployer of each orchestrator that gill knows, by the name of
// the orchestrator. A factory may connect to the target, because gill opens only the
// Deployer that it uses.
type Factories map[string]func(ctx context.Context, cfg Config) (Deployer, error)

// Open opens the Deployer of an orchestrator.
func (f Factories) Open(ctx context.Context, orchestratorName string, cfg Config) (Deployer, error) {
	openDeployer, err := plugin.Find("orchestrator", f, orchestratorName)
	if err != nil {
		return nil, err
	}
	deployer, err := openDeployer(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("orchestrator %s: %w", orchestratorName, err)
	}
	return deployer, nil
}
