// Package compose deploys an installation as containers of a Docker
// Engine, as docker compose up --wait does. The containers have the labels of docker
// compose, so that docker compose ps and docker compose logs show them.
package compose

import (
	"context"

	"github.com/sntns/nemo/next/pkg/docker"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/installer"
	"github.com/sntns/nemo/next/pkg/installer/dockerclient"
)

// Name is the orchestrator's name in a manifest.
const Name = "compose"

// Deployer deploys an installation on a Docker Engine.
type Deployer struct {
	dockerClient *docker.Client
	events       event.Sink
}

var _ installer.Deployer = (*Deployer)(nil)

// Open connects to the Docker Engine of the target.
func Open(ctx context.Context, cfg installer.Config) (installer.Deployer, error) {
	dockerClient, err := dockerclient.ConnectToTarget(ctx)
	if err != nil {
		return nil, err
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
