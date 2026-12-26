package swarm

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/api/types/swarm"
	"github.com/moby/moby/client"

	"github.com/sntns/nemo/next/pkg/docker"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/labels"
	"github.com/sntns/nemo/next/pkg/target"
)

// stuckNetworkDocker is the Docker of a manager that accepts the removal of the
// network shop_default and still has it afterwards. The service shop_web is on
// the network.
type stuckNetworkDocker struct {
	client.APIClient
	service swarm.Service
	changes []string

	// onlyManagerHasNetwork says that the Swarm removed the network, and that what
	// the manager still has is its own copy: no service can be put on it.
	onlyManagerHasNetwork bool
}

func newStuckNetworkDocker() *stuckNetworkDocker {
	replicas := uint64(3)
	return &stuckNetworkDocker{
		service: swarm.Service{
			ID: "web",
			Spec: swarm.ServiceSpec{
				Annotations: swarm.Annotations{
					Name:   "shop_web",
					Labels: map[string]string{labels.Stack: "shop"},
				},
				Mode: swarm.ServiceMode{Replicated: &swarm.ReplicatedService{Replicas: &replicas}},
				TaskTemplate: swarm.TaskSpec{
					Networks: []swarm.NetworkAttachmentConfig{{Target: "former"}},
				},
			},
		},
	}
}

func (d *stuckNetworkDocker) NetworkList(context.Context, client.NetworkListOptions) (client.NetworkListResult, error) {
	stuckNetwork := network.Summary{Network: network.Network{
		Name:   "shop_default",
		ID:     "former",
		Labels: map[string]string{labels.Stack: "shop"},
	}}
	return client.NetworkListResult{Items: []network.Summary{stuckNetwork}}, nil
}

func (d *stuckNetworkDocker) NetworkRemove(_ context.Context, networkID string, _ client.NetworkRemoveOptions) (client.NetworkRemoveResult, error) {
	d.changes = append(d.changes, "remove network "+networkID)
	return client.NetworkRemoveResult{}, nil
}

func (d *stuckNetworkDocker) NetworkCreate(_ context.Context, networkName string, _ client.NetworkCreateOptions) (client.NetworkCreateResult, error) {
	d.changes = append(d.changes, "create network "+networkName)
	return client.NetworkCreateResult{}, fmt.Errorf("network with name %s already exists", networkName)
}

func (d *stuckNetworkDocker) ServiceList(context.Context, client.ServiceListOptions) (client.ServiceListResult, error) {
	return client.ServiceListResult{Items: []swarm.Service{copyService(d.service)}}, nil
}

func (d *stuckNetworkDocker) ServiceInspect(context.Context, string, client.ServiceInspectOptions) (client.ServiceInspectResult, error) {
	return client.ServiceInspectResult{Service: copyService(d.service)}, nil
}

func (d *stuckNetworkDocker) ServiceUpdate(_ context.Context, serviceID string, options client.ServiceUpdateOptions) (client.ServiceUpdateResult, error) {
	networkRemoved := slices.Contains(d.changes, "remove network former")
	if d.onlyManagerHasNetwork && networkRemoved && len(options.Spec.TaskTemplate.Networks) > 0 {
		return client.ServiceUpdateResult{}, fmt.Errorf("network former not found")
	}
	d.service.Spec = options.Spec
	change := fmt.Sprintf("update %s: %d replicas", serviceID, *options.Spec.Mode.Replicated.Replicas)
	for _, attachment := range options.Spec.TaskTemplate.Networks {
		change += " on " + attachment.Target
	}
	d.changes = append(d.changes, change)
	return client.ServiceUpdateResult{}, nil
}

func (d *stuckNetworkDocker) TaskList(context.Context, client.TaskListOptions) (client.TaskListResult, error) {
	return client.TaskListResult{}, nil
}

func (d *stuckNetworkDocker) NodeList(context.Context, client.NodeListOptions) (client.NodeListResult, error) {
	return client.NodeListResult{}, nil
}

// copyService copies what stopService changes in a service, as the client of a
// real Docker does by decoding a new one.
func copyService(service swarm.Service) swarm.Service {
	replicas := *service.Spec.Mode.Replicated.Replicas
	service.Spec.Mode.Replicated = &swarm.ReplicatedService{Replicas: &replicas}
	service.Spec.Labels = map[string]string{labels.Stack: service.Spec.Labels[labels.Stack]}
	return service
}

const timeoutError = "network shop_default was removed from the Swarm, but the manager still has it after 30s: a container may still be on it. Run docker network inspect shop_default on the manager to see its containers"

func newClusterOnStuckNetwork(dockerAPI *stuckNetworkDocker) *Orchestrator {
	return &Orchestrator{
		stackName:    "shop",
		dockerClient: docker.New(dockerAPI),
		events:       event.Discard,
	}
}

func TestRemoveNetworkTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		dockerAPI := newStuckNetworkDocker()
		cluster := newClusterOnStuckNetwork(dockerAPI)

		err := cluster.RemoveNetwork(t.Context(), "shop_default")

		if err == nil || !strings.Contains(err.Error(), timeoutError) {
			t.Errorf("expected the error of a network that is still there, got %v", err)
		}
	})
}

// The former network is still there after the timeout: the services go back on
// it.
func TestRecreateNetworkTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		dockerAPI := newStuckNetworkDocker()
		cluster := newClusterOnStuckNetwork(dockerAPI)

		err := cluster.RecreateNetwork(t.Context(), target.Network{Name: "shop_default", Hash: "sha256:2"})

		if err == nil || !strings.Contains(err.Error(), timeoutError) {
			t.Errorf("expected the error of a network that is still there, got %v", err)
		}
		expectedChanges := []string{
			"update web: 0 replicas on former",
			"update web: 0 replicas",
			"remove network former",
			"update web: 3 replicas on former",
		}
		if !slices.Equal(dockerAPI.changes, expectedChanges) {
			t.Errorf("expected the changes\n%s\ngot\n%s", strings.Join(expectedChanges, "\n"), strings.Join(dockerAPI.changes, "\n"))
		}
	})
}

// A real Swarm answers "network <ID> not found" to a service that is put on a
// network that it removed, even while the manager still lists the network.
func TestRecreateNetworkTimeoutOnRemovedNetwork(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		dockerAPI := newStuckNetworkDocker()
		dockerAPI.onlyManagerHasNetwork = true
		cluster := newClusterOnStuckNetwork(dockerAPI)

		err := cluster.RecreateNetwork(t.Context(), target.Network{Name: "shop_default", Hash: "sha256:2"})

		if err == nil {
			t.Fatal("expected an error, got none")
		}
		expectedTexts := []string{
			"the services of stack shop are stopped, because network shop_default could not be created again. Run nemo up to start them: ",
			timeoutError,
			"reconnecting shop_web to network shop_default: network former not found",
		}
		for _, expectedText := range expectedTexts {
			if !strings.Contains(err.Error(), expectedText) {
				t.Errorf("expected %q in the error, got %v", expectedText, err)
			}
		}
	})
}
