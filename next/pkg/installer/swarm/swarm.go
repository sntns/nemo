// Package swarm deploys an installation as services of a Swarm cluster, as docker
// stack deploy does, and waits until they run.
package swarm

import (
	"context"
	"errors"
	"fmt"

	"github.com/sntns/nemo/next/pkg/docker"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/installer"
	"github.com/sntns/nemo/next/pkg/installer/dockerclient"
)

// Name is the orchestrator's name in a manifest.
const Name = "swarm"

// Deployer deploys an installation on a Swarm, through one of its managers.
type Deployer struct {
	dockerClient *docker.Client
	events       event.Sink
}

var _ installer.Deployer = (*Deployer)(nil)

// Open connects to the Docker Engine of the target. It returns an error if this
// Docker Engine is not a manager of a Swarm.
func Open(ctx context.Context, cfg installer.Config) (installer.Deployer, error) {
	dockerClient, err := dockerclient.ConnectToTarget(ctx)
	if err != nil {
		return nil, err
	}
	info, err := dockerClient.Info(ctx)
	if err != nil {
		return nil, errors.Join(err, dockerClient.Close())
	}
	if !info.Swarm.ControlAvailable {
		err := fmt.Errorf("the Docker of the target is not a manager of a Swarm (state: %s): run docker swarm init on the target, or give the address of a manager", info.Swarm.LocalNodeState)
		return nil, errors.Join(err, dockerClient.Close())
	}
	return &Deployer{
		dockerClient: dockerClient,
		events:       event.SinkOrDiscard(cfg.Events),
	}, nil
}

// Close closes the connection to Docker.
func (d *Deployer) Close() error {
	return d.dockerClient.Close()
}

// emitStep emits the status of the step of a resource.
func (d *Deployer) emitStep(resource string, status event.Status, text string) {
	d.events.Emit(event.Event{
		Kind:     event.Step,
		Resource: resource,
		Status:   status,
		Text:     text,
	})
}
