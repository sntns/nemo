// Package swarm is the orchestrator that nemo uses when the target is a Swarm
// cluster. It creates the overlay networks and the volumes of a stack. The ID of
// the target is the ID of the cluster.
package swarm

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/moby/moby/api/types/swarm"
	"github.com/moby/moby/client"

	"github.com/sntns/nemo/internal/dockerhost"
	"github.com/sntns/nemo/pkg/docker"
	"github.com/sntns/nemo/pkg/errdefs"
	"github.com/sntns/nemo/pkg/event"
	"github.com/sntns/nemo/pkg/labels"
	"github.com/sntns/nemo/pkg/orchestrator"
	"github.com/sntns/nemo/pkg/orchestrator/dockerimage"
	"github.com/sntns/nemo/pkg/plugin"
	"github.com/sntns/nemo/pkg/target"
)

// Name is the orchestrator's name in a manifest.
const Name = "swarm"

// pollInterval is the time between two reads of what nemo waits for.
const pollInterval = 250 * time.Millisecond

// namespaceLabel is the label by which docker stack finds what belongs to a
// stack.
const namespaceLabel = "com.docker.stack.namespace"

// Orchestrator manages one stack on a Swarm. It reaches the Swarm through one of
// its managers.
type Orchestrator struct {
	stackName string
	endpoint  target.Endpoint
	// getGillImage returns the image of gill, which nemo runs on the nodes to
	// reach their Docker. It is nil, or returns an empty string, if there is no
	// image.
	getGillImage func() string
	keychain     authn.Keychain
	events       event.Sink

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

// Open returns the orchestrator of a stack. It connects to the manager at the
// first call that needs it.
func Open(config plugin.Config) (orchestrator.Orchestrator, error) {
	// This orchestrator has no settings: any key is refused.
	if err := config.Settings.Decode(&struct{}{}); err != nil {
		return nil, err
	}
	return &Orchestrator{
		stackName:    config.Stack,
		endpoint:     config.Endpoint,
		getGillImage: config.GetGillImage,
		keychain:     config.Keychain,
		events:       event.SinkOrDiscard(config.Events),
	}, nil
}

// connect returns the client of the manager's Docker. It creates the client at
// the first call.
func (cluster *Orchestrator) connect() (*docker.Client, error) {
	cluster.mu.Lock()
	defer cluster.mu.Unlock()
	if cluster.dockerClient != nil {
		return cluster.dockerClient, nil
	}
	apiClient, err := dockerhost.NewClient(cluster.endpoint)
	if err != nil {
		return nil, fmt.Errorf("cannot connect to the Docker of the target: %w", err)
	}
	cluster.dockerClient = docker.New(apiClient)
	cluster.imageStore = dockerimage.NewStore(cluster.dockerClient)
	return cluster.dockerClient, nil
}

// connectImageStore returns the image store of the manager's Docker. It connects at
// the first call.
func (cluster *Orchestrator) connectImageStore() (*dockerimage.Store, error) {
	if _, err := cluster.connect(); err != nil {
		return nil, err
	}
	return cluster.imageStore, nil
}

// Capabilities reports that the target has a Docker.
func (cluster *Orchestrator) Capabilities() target.Capabilities {
	return target.Capabilities{HasDocker: true}
}

// GetIdentity returns the ID of the Swarm cluster. It returns an error if the
// Docker is not a manager of a Swarm.
func (cluster *Orchestrator) GetIdentity(ctx context.Context) (target.Identity, error) {
	dockerClient, err := cluster.connect()
	if err != nil {
		return target.Identity{}, err
	}
	info, err := dockerClient.Info(ctx)
	if err != nil {
		return target.Identity{}, err
	}
	if info.Swarm.Cluster != nil && info.Swarm.ControlAvailable {
		return target.Identity{Kind: Name, ID: info.Swarm.Cluster.ID}, nil
	}

	detail := fmt.Sprintf("The Swarm state of this Docker is %s. %s", info.Swarm.LocalNodeState, info.Swarm.Error)
	switch info.Swarm.LocalNodeState {
	case swarm.LocalNodeStateInactive, "":
		detail = "Run docker swarm init on the target, or use the compose orchestrator."
	case swarm.LocalNodeStateActive:
		detail = "This Docker is a worker: give the address of a manager."
	}
	diagnostic := errdefs.NewErrorDiagnostic("target.orchestrator", errdefs.ErrPrecondition, "the Docker of %s is not a manager of a Swarm", info.Name)
	return target.Identity{}, errdefs.Diagnostics{diagnostic.WithDetail(detail)}
}

// ReadAddress returns the address of the manager's Docker.
func (cluster *Orchestrator) ReadAddress() (target.Address, error) {
	return dockerhost.ReadAddress(cluster.endpoint)
}

// GetAccess returns what an installer needs to reach the manager's Docker.
func (cluster *Orchestrator) GetAccess(context.Context) (target.Access, error) {
	endpoint, err := dockerhost.ResolveEndpoint(cluster.endpoint)
	if err != nil {
		return target.Access{}, err
	}
	return target.NewDockerAccess(endpoint), nil
}

// Close closes the connection to the manager.
func (cluster *Orchestrator) Close() error {
	cluster.mu.Lock()
	defer cluster.mu.Unlock()
	if cluster.dockerClient == nil {
		return nil
	}
	return cluster.dockerClient.Close()
}

// stackLabelFilter selects what has the label of the stack.
func (cluster *Orchestrator) stackLabelFilter() client.Filters {
	return client.Filters{}.Add("label", labels.Stack+"="+cluster.stackName)
}

func (cluster *Orchestrator) listSwarmServices(ctx context.Context, filters client.Filters) ([]swarm.Service, error) {
	dockerClient, err := cluster.connect()
	if err != nil {
		return nil, err
	}
	services, err := dockerClient.API().ServiceList(ctx, client.ServiceListOptions{Filters: filters, Status: true})
	if err != nil {
		return nil, fmt.Errorf("listing services: %w", err)
	}
	return services.Items, nil
}

func (cluster *Orchestrator) listSwarmTasks(ctx context.Context, filters client.Filters) ([]swarm.Task, error) {
	dockerClient, err := cluster.connect()
	if err != nil {
		return nil, err
	}
	tasks, err := dockerClient.API().TaskList(ctx, client.TaskListOptions{Filters: filters})
	if err != nil {
		return nil, fmt.Errorf("listing tasks: %w", err)
	}
	return tasks.Items, nil
}

// listSwarmNodes returns the nodes of the Swarm, by their ID.
func (cluster *Orchestrator) listSwarmNodes(ctx context.Context) (map[string]swarm.Node, error) {
	dockerClient, err := cluster.connect()
	if err != nil {
		return nil, err
	}
	nodes, err := dockerClient.API().NodeList(ctx, client.NodeListOptions{})
	if err != nil {
		return nil, fmt.Errorf("listing nodes: %w", err)
	}
	swarmNodes := map[string]swarm.Node{}
	for _, swarmNode := range nodes.Items {
		swarmNodes[swarmNode.ID] = swarmNode
	}
	return swarmNodes, nil
}
