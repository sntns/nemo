package swarm

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	api "github.com/moby/moby/api/types/swarm"
	"github.com/moby/moby/api/types/system"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/labels"
	"github.com/sntns/nemo/next/pkg/plugin"
	"github.com/sntns/nemo/next/pkg/target"
)

func TestGetIdentity(t *testing.T) {
	tests := []struct {
		name  string
		swarm api.Info
		// expectedDetail is empty for a manager. nemo makes no Swarm: it says how.
		expectedDetail string
	}{
		{
			name: "a manager",
			swarm: api.Info{
				LocalNodeState:   api.LocalNodeStateActive,
				ControlAvailable: true,
				Cluster:          &api.ClusterInfo{ID: "k2x9"},
			},
		},
		{
			name:           "no Swarm",
			swarm:          api.Info{LocalNodeState: api.LocalNodeStateInactive},
			expectedDetail: "docker swarm init",
		},
		{
			name:           "a worker",
			swarm:          api.Info{LocalNodeState: api.LocalNodeStateActive},
			expectedDetail: "the address of a manager",
		},
		{
			name:           "a locked Swarm",
			swarm:          api.Info{LocalNodeState: api.LocalNodeStateLocked, Error: "Swarm is encrypted and needs to be unlocked"},
			expectedDetail: "needs to be unlocked",
		},
		{
			name:           "a Swarm in an error",
			swarm:          api.Info{LocalNodeState: api.LocalNodeStateError, Error: "no route to host"},
			expectedDetail: "no route to host",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			docker := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
				response.Header().Set("Api-Version", "1.57")
				if strings.HasSuffix(request.URL.Path, "/info") {
					_ = json.NewEncoder(response).Encode(system.Info{Name: "vm1", Swarm: tc.swarm})
				}
			}))
			defer docker.Close()
			openedOrchestrator, err := Open(plugin.Config{Stack: "shop", Endpoint: target.Endpoint{Host: "tcp://" + docker.Listener.Addr().String()}})
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = openedOrchestrator.Close() }()

			identity, err := openedOrchestrator.GetIdentity(t.Context())

			if tc.expectedDetail == "" {
				if err != nil {
					t.Fatal(err)
				}
				expectedIdentity := target.Identity{Kind: Name, ID: "k2x9"}
				if identity != expectedIdentity {
					t.Errorf("expected the identity %v, got %v", expectedIdentity, identity)
				}
				return
			}
			if !errors.Is(err, errdefs.ErrPrecondition) {
				t.Fatalf("expected errdefs.ErrPrecondition, got %v", err)
			}
			if !strings.Contains(err.Error(), tc.expectedDetail) {
				t.Errorf("expected the error %q, got %v", tc.expectedDetail, err)
			}
		})
	}
}

// A service that is stopped runs nothing in any mode, and gill does not take it
// for one that is as it was made.
func TestStopService(t *testing.T) {
	three := uint64(3)
	tests := []struct {
		name  string
		mode  api.ServiceMode
		check func(t *testing.T, spec api.ServiceSpec)
	}{
		{
			name: "replicated",
			mode: api.ServiceMode{Replicated: &api.ReplicatedService{Replicas: &three}},
			check: func(t *testing.T, spec api.ServiceSpec) {
				if *spec.Mode.Replicated.Replicas != 0 {
					t.Errorf("expected no replica, got %d", *spec.Mode.Replicated.Replicas)
				}
			},
		},
		{
			name: "replicated job",
			mode: api.ServiceMode{ReplicatedJob: &api.ReplicatedJob{MaxConcurrent: &three, TotalCompletions: &three}},
			check: func(t *testing.T, spec api.ServiceSpec) {
				if *spec.Mode.ReplicatedJob.MaxConcurrent != 0 || *spec.Mode.ReplicatedJob.TotalCompletions != 0 {
					t.Errorf("expected no completion, got %d at once and %d in all", *spec.Mode.ReplicatedJob.MaxConcurrent, *spec.Mode.ReplicatedJob.TotalCompletions)
				}
			},
		},
		{
			name: "global",
			mode: api.ServiceMode{Global: &api.GlobalService{}},
			check: func(t *testing.T, spec api.ServiceSpec) {
				if spec.TaskTemplate.Placement == nil || spec.TaskTemplate.Placement.Constraints[0] != impossibleConstraint {
					t.Errorf("expected the impossible constraint, got %+v", spec.TaskTemplate.Placement)
				}
			},
		},
		{
			name: "global job",
			mode: api.ServiceMode{GlobalJob: &api.GlobalJob{}},
			check: func(t *testing.T, spec api.ServiceSpec) {
				if spec.TaskTemplate.Placement == nil || spec.TaskTemplate.Placement.Constraints[0] != impossibleConstraint {
					t.Errorf("expected the impossible constraint, got %+v", spec.TaskTemplate.Placement)
				}
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var updatedSpec api.ServiceSpec
			docker := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
				response.Header().Set("Api-Version", "1.57")
				switch request.Method {
				case http.MethodGet:
					_ = json.NewEncoder(response).Encode(api.Service{
						ID: "s1",
						Spec: api.ServiceSpec{
							Annotations: api.Annotations{Name: "shop_api", Labels: map[string]string{labels.Stack: "shop", labels.Hash: "4e"}},
							Mode:        tc.mode,
						},
					})
				case http.MethodPost:
					_ = json.NewDecoder(request.Body).Decode(&updatedSpec)
					_, _ = response.Write([]byte("{}"))
				}
			}))
			defer docker.Close()
			openedOrchestrator, err := Open(plugin.Config{Stack: "shop", Endpoint: target.Endpoint{Host: "tcp://" + docker.Listener.Addr().String()}})
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = openedOrchestrator.Close() }()

			if err := openedOrchestrator.(*Orchestrator).stopService(t.Context(), "s1"); err != nil {
				t.Fatal(err)
			}

			if _, hasHash := updatedSpec.Labels[labels.Hash]; hasHash {
				t.Error("expected no hash on a stopped service")
			}
			if updatedSpec.Labels[labels.Stack] != "shop" {
				t.Errorf("expected the label of the stack, got %v", updatedSpec.Labels)
			}
			tc.check(t, updatedSpec)
		})
	}
}

// Swarm answers the removal of a service before it says to its tasks to stop.
func TestIsTaskStopping(t *testing.T) {
	services := []api.Service{{ID: "there"}}
	tests := []struct {
		name       string
		task       api.Task
		isStopping bool
	}{
		{
			name:       "to run",
			task:       api.Task{ServiceID: "there", DesiredState: api.TaskStateRunning},
			isStopping: false,
		},
		{
			name:       "to complete",
			task:       api.Task{ServiceID: "there", DesiredState: api.TaskStateComplete},
			isStopping: false,
		},
		{
			name:       "to shut down",
			task:       api.Task{ServiceID: "there", DesiredState: api.TaskStateShutdown},
			isStopping: true,
		},
		{
			name:       "to remove",
			task:       api.Task{ServiceID: "there", DesiredState: api.TaskStateRemove},
			isStopping: true,
		},
		{
			name:       "of a service that is gone",
			task:       api.Task{ServiceID: "gone", DesiredState: api.TaskStateRunning},
			isStopping: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			isStopping := isTaskStopping(tc.task, services)
			if isStopping != tc.isStopping {
				t.Errorf("expected isStopping %t, got %t", tc.isStopping, isStopping)
			}
		})
	}
}
