// Package compose is the orchestrator that nemo uses when the target is one
// Docker, where gill deploys with compose. It creates the networks and the
// volumes of a stack. The ID of the target is the ID of the Docker engine.
package compose

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"

	"github.com/sntns/nemo/internal/dockerhost"
	"github.com/sntns/nemo/pkg/docker"
	"github.com/sntns/nemo/pkg/labels"
	"github.com/sntns/nemo/pkg/orchestrator"
	"github.com/sntns/nemo/pkg/orchestrator/dockerimage"
	"github.com/sntns/nemo/pkg/plugin"
	"github.com/sntns/nemo/pkg/target"
)

// Name is the orchestrator's name in a manifest.
const Name = "compose"

// projectLabel is the label by which docker compose finds what belongs to a
// project.
const projectLabel = "com.docker.compose.project"

// Orchestrator manages one stack on one Docker.
type Orchestrator struct {
	stackName string
	endpoint  target.Endpoint

	mu           sync.Mutex
	dockerClient *docker.Client
	// imageStore is created once with the client: it has the locks of the images
	// that are being loaded.
	imageStore *dockerimage.Store
}

var (
	_ orchestrator.Orchestrator   = (*Orchestrator)(nil)
	_ orchestrator.AddressReader  = (*Orchestrator)(nil)
	_ orchestrator.NetworkManager = (*Orchestrator)(nil)
	_ orchestrator.VolumeManager  = (*Orchestrator)(nil)
	_ orchestrator.ServiceReader  = (*Orchestrator)(nil)
	_ orchestrator.ImageRemover   = (*Orchestrator)(nil)
	_ orchestrator.ImageLoader    = (*Orchestrator)(nil)
)

// Open returns the orchestrator of a stack. It connects to Docker at the first
// call that needs it.
func Open(config plugin.Config) (orchestrator.Orchestrator, error) {
	// This orchestrator has no settings: any key is refused.
	if err := config.Settings.Decode(&struct{}{}); err != nil {
		return nil, err
	}
	return &Orchestrator{
		stackName: config.Stack,
		endpoint:  config.Endpoint,
	}, nil
}

// connect returns the client of the Docker. It creates the client at the first
// call.
func (compose *Orchestrator) connect() (*docker.Client, error) {
	compose.mu.Lock()
	defer compose.mu.Unlock()
	if compose.dockerClient != nil {
		return compose.dockerClient, nil
	}
	apiClient, err := dockerhost.NewClient(compose.endpoint)
	if err != nil {
		return nil, fmt.Errorf("cannot connect to the Docker of the target: %w", err)
	}
	compose.dockerClient = docker.New(apiClient)
	compose.imageStore = dockerimage.NewStore(compose.dockerClient)
	return compose.dockerClient, nil
}

// connectImageStore returns the image store of the Docker. It connects at the first
// call.
func (compose *Orchestrator) connectImageStore() (*dockerimage.Store, error) {
	if _, err := compose.connect(); err != nil {
		return nil, err
	}
	return compose.imageStore, nil
}

// Capabilities reports that the target has a Docker.
func (compose *Orchestrator) Capabilities() target.Capabilities {
	return target.Capabilities{HasDocker: true}
}

// GetIdentity returns the ID of the Docker engine.
func (compose *Orchestrator) GetIdentity(ctx context.Context) (target.Identity, error) {
	dockerClient, err := compose.connect()
	if err != nil {
		return target.Identity{}, err
	}
	info, err := dockerClient.Info(ctx)
	if err != nil {
		return target.Identity{}, err
	}
	return target.Identity{Kind: Name, ID: info.ID}, nil
}

// ReadAddress returns the address of the Docker.
func (compose *Orchestrator) ReadAddress() (target.Address, error) {
	return dockerhost.ReadAddress(compose.endpoint)
}

// GetAccess returns what an installer needs to reach the Docker.
func (compose *Orchestrator) GetAccess(context.Context) (target.Access, error) {
	endpoint, err := dockerhost.ResolveEndpoint(compose.endpoint)
	if err != nil {
		return target.Access{}, err
	}
	return target.NewDockerAccess(endpoint), nil
}

// Close closes the connection to the Docker.
func (compose *Orchestrator) Close() error {
	compose.mu.Lock()
	defer compose.mu.Unlock()
	if compose.dockerClient == nil {
		return nil
	}
	return compose.dockerClient.Close()
}

// stackLabelFilter selects what has the label of the stack.
func (compose *Orchestrator) stackLabelFilter() client.Filters {
	return client.Filters{}.Add("label", labels.Stack+"="+compose.stackName)
}

// getContainerName returns the name of a container, or the start of its ID if it
// has no name.
func getContainerName(summary container.Summary) string {
	if len(summary.Names) == 0 {
		return summary.ID[:12]
	}
	return strings.TrimPrefix(summary.Names[0], "/")
}
