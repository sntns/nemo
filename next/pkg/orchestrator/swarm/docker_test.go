package swarm_test

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/moby/moby/api/types/network"
	api "github.com/moby/moby/api/types/swarm"
	"github.com/moby/moby/api/types/system"
	"github.com/moby/moby/api/types/volume"

	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/labels"
	"github.com/sntns/nemo/next/pkg/orchestrator/swarm"
	"github.com/sntns/nemo/next/pkg/plugin"
	"github.com/sntns/nemo/next/pkg/target"
)

// managerDocker is the Docker of a manager of a Swarm, with the network
// shop_default of the stack shop. It notes each change that it is asked.
type managerDocker struct {
	mutex    sync.Mutex
	nodes    []api.Node
	services []api.Service
	tasks    []api.Task
	// attachedContainers are the tasks of the containers that a user put on a network.
	attachedContainers []api.Task
	// endingTaskPolls is how many times the tasks are listed before they end.
	endingTaskPolls int
	// failures are what the changes that fail say, each once.
	failures map[string]string
	// jobOutput is what the nodes print of a job.
	jobOutput string
	// serviceOutputs are what the services print, by the ID of the service.
	serviceOutputs map[string]string
	// volumes are those of the manager, which its Docker lists.
	volumes []volume.Volume
	changes []string
}

func (docker *managerDocker) ServeHTTP(response http.ResponseWriter, request *http.Request) {
	docker.mutex.Lock()
	defer docker.mutex.Unlock()
	response.Header().Set("Api-Version", "1.57")
	response.Header().Set("Content-Type", "application/json")
	_, path, _ := strings.Cut(strings.TrimPrefix(request.URL.Path, "/"), "/")
	resource, name, _ := strings.Cut(path, "/")

	if request.Method == http.MethodGet || request.Method == http.MethodHead {
		switch {
		case path == "info":
			_ = json.NewEncoder(response).Encode(system.Info{Name: "vm1", Swarm: api.Info{NodeID: "n1"}})
		case path == "nodes":
			_ = json.NewEncoder(response).Encode(docker.nodes)
		case path == "tasks" && strings.Contains(request.URL.Query().Get("filters"), "job"):
			jobTasks := []api.Task{}
			for _, node := range docker.nodes {
				jobTasks = append(jobTasks, api.Task{NodeID: node.ID, Status: api.TaskStatus{State: api.TaskStateComplete}})
			}
			_ = json.NewEncoder(response).Encode(jobTasks)
		case path == "tasks" && strings.Contains(request.URL.Query().Get("filters"), "attachment"):
			// Swarm also keeps the tasks of the containers that are gone.
			attachedContainers := docker.attachedContainers
			if !strings.Contains(request.URL.Query().Get("filters"), "running") {
				attachedContainers = append(slices.Clone(attachedContainers), newAttachedContainer("former"))
			}
			_ = json.NewEncoder(response).Encode(attachedContainers)
		case path == "tasks":
			_ = json.NewEncoder(response).Encode(docker.tasks)
			docker.endingTaskPolls--
			if docker.endingTaskPolls == 0 {
				docker.tasks = nil
			}
		case path == "volumes":
			_ = json.NewEncoder(response).Encode(volume.ListResponse{Volumes: docker.volumes})
		case path == "networks":
			networks := []network.Summary{}
			if !slices.Contains(docker.changes, "DELETE networks/former") {
				networks = append(networks, network.Summary{Network: network.Network{
					Name:   "shop_default",
					ID:     "former",
					Driver: "overlay",
					Labels: map[string]string{labels.Stack: "shop", labels.Hash: "sha256:1"},
				}})
			}
			_ = json.NewEncoder(response).Encode(networks)
		case path == "services":
			var services []api.Service
			for _, service := range docker.services {
				_, installationFilter, isFiltered := strings.Cut(request.URL.Query().Get("filters"), labels.Installation+"=")
				if !isFiltered || strings.HasPrefix(installationFilter, service.Spec.Labels[labels.Installation]+`"`) {
					services = append(services, service)
				}
			}
			_ = json.NewEncoder(response).Encode(services)
		case strings.HasSuffix(path, "/logs"):
			output := docker.jobOutput
			if serviceOutput, ok := docker.serviceOutputs[strings.TrimSuffix(name, "/logs")]; ok {
				output = serviceOutput
			}
			// A frame of Docker: the standard output, and how long it is.
			frame := []byte{1, 0, 0, 0}
			frame = binary.BigEndian.AppendUint32(frame, uint32(len(output)))
			_, _ = response.Write(append(frame, output...))
		case resource == "services":
			for _, service := range docker.services {
				if service.ID == name {
					_ = json.NewEncoder(response).Encode(service)
				}
			}
		}
		return
	}

	var spec struct {
		api.ServiceSpec
	}
	if request.Method == http.MethodPost {
		_ = json.NewDecoder(request.Body).Decode(&spec)
	}
	change := request.Method + " " + path
	if resource == "networks" && spec.Labels != nil {
		change += " " + spec.Labels[labels.Hash]
	}
	if resource == "services" && request.Method == http.MethodPost {
		change += " " + describeSpec(spec.ServiceSpec)
	}
	docker.changes = append(docker.changes, change)
	if message, ok := docker.failures[change]; ok {
		delete(docker.failures, change)
		response.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(response).Encode(map[string]string{"message": message})
		return
	}
	switch {
	case path == "networks/create":
		response.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(response).Encode(network.CreateResponse{ID: "made-of-" + spec.Labels[labels.Hash]})
	case path == "services/create":
		response.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(response).Encode(api.ServiceCreateResponse{ID: "job"})
	case strings.HasSuffix(path, "/update"):
		for i := range docker.services {
			if docker.services[i].ID == strings.TrimSuffix(name, "/update") {
				docker.services[i].Spec = spec.ServiceSpec
			}
		}
		_, _ = response.Write([]byte("{}"))
	}
}

// describeSpec says what the tests look at in the specification of a service.
func describeSpec(spec api.ServiceSpec) string {
	description := spec.Name
	if spec.Mode.Replicated != nil {
		description += fmt.Sprintf(" replicas=%d", *spec.Mode.Replicated.Replicas)
	}
	for _, attachment := range spec.TaskTemplate.Networks {
		description += " on " + attachment.Target
	}
	if spec.Labels[labels.Hash] != "" {
		description += " hash=" + spec.Labels[labels.Hash]
	}
	return description
}

// openManager opens the orchestrator of the stack shop on this Docker.
func openManager(t *testing.T, docker *managerDocker, events event.Sink) *swarm.Orchestrator {
	t.Helper()
	server := httptest.NewServer(docker)
	t.Cleanup(server.Close)
	openedOrchestrator, err := swarm.Open(plugin.Config{
		Stack:        "shop",
		Endpoint:     target.Endpoint{Host: "tcp://" + server.Listener.Addr().String()},
		GetGillImage: func() string { return "registry.example.com/gill:1" },
		Keychain:     authn.NewMultiKeychain(),
		Events:       events,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = openedOrchestrator.Close() })
	return openedOrchestrator.(*swarm.Orchestrator)
}
