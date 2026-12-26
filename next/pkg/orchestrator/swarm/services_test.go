package swarm_test

import (
	"testing"

	api "github.com/moby/moby/api/types/swarm"

	"github.com/sntns/nemo/next/pkg/labels"
	"github.com/sntns/nemo/next/pkg/orchestrator"
)

func TestListServices(t *testing.T) {
	two := uint64(2)
	replicated := api.ServiceMode{Replicated: &api.ReplicatedService{}}
	tests := []struct {
		name            string
		mode            api.ServiceMode
		status          *api.ServiceStatus
		taskStates      []api.TaskState
		expectedState   string
		expectedRunning int
		expectedDesired int
	}{
		{
			name:            "a service that runs",
			mode:            replicated,
			status:          &api.ServiceStatus{RunningTasks: 2, DesiredTasks: 2},
			expectedState:   "running",
			expectedRunning: 2,
			expectedDesired: 2,
		},
		{
			name:          "a service without a status",
			mode:          replicated,
			expectedState: "running",
		},
		{
			name:            "a service that starts",
			mode:            replicated,
			status:          &api.ServiceStatus{RunningTasks: 1, DesiredTasks: 3},
			taskStates:      []api.TaskState{api.TaskStateRunning, api.TaskStatePreparing, api.TaskStateStarting},
			expectedState:   "preparing",
			expectedRunning: 1,
			expectedDesired: 3,
		},
		{
			name:            "a service with a task that failed",
			mode:            replicated,
			status:          &api.ServiceStatus{RunningTasks: 0, DesiredTasks: 2},
			taskStates:      []api.TaskState{api.TaskStateNew, api.TaskStateRejected, api.TaskStateFailed},
			expectedState:   "rejected",
			expectedDesired: 2,
		},
		{
			name:            "a service without a task",
			mode:            replicated,
			status:          &api.ServiceStatus{RunningTasks: 0, DesiredTasks: 1},
			expectedState:   "pending",
			expectedDesired: 1,
		},
		{
			name:            "a job that completed",
			mode:            api.ServiceMode{ReplicatedJob: &api.ReplicatedJob{}},
			status:          &api.ServiceStatus{CompletedTasks: 1},
			expectedState:   "complete",
			expectedRunning: 1,
			expectedDesired: 1,
		},
		{
			name:            "a job of two that completed one",
			mode:            api.ServiceMode{ReplicatedJob: &api.ReplicatedJob{TotalCompletions: &two}},
			status:          &api.ServiceStatus{RunningTasks: 1, DesiredTasks: 1, CompletedTasks: 1},
			taskStates:      []api.TaskState{api.TaskStateComplete, api.TaskStateRunning},
			expectedState:   "running",
			expectedRunning: 1,
			expectedDesired: 2,
		},
		{
			name:            "a global job that one node has to run yet",
			mode:            api.ServiceMode{GlobalJob: &api.GlobalJob{}},
			status:          &api.ServiceStatus{DesiredTasks: 1, CompletedTasks: 2},
			taskStates:      []api.TaskState{api.TaskStateAssigned},
			expectedState:   "assigned",
			expectedRunning: 2,
			expectedDesired: 3,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			docker := &managerDocker{
				services: []api.Service{{
					ID: "s1",
					Spec: api.ServiceSpec{
						Annotations: api.Annotations{
							Name:   "shop_api",
							Labels: map[string]string{labels.Stack: "shop", labels.Installation: "api"},
						},
						Mode: tc.mode,
					},
					ServiceStatus: tc.status,
				}},
				tasks: []api.Task{{ServiceID: "another", Status: api.TaskStatus{State: api.TaskStateFailed}}},
			}
			for _, state := range tc.taskStates {
				docker.tasks = append(docker.tasks, api.Task{ServiceID: "s1", Status: api.TaskStatus{State: state}})
			}

			services, err := openManager(t, docker, nil).ListServices(t.Context())

			if err != nil {
				t.Fatal(err)
			}
			if len(services) != 1 {
				t.Fatalf("expected one service, got %+v", services)
			}
			expectedService := orchestrator.Service{
				Installation: "api",
				Name:         "shop_api",
				State:        tc.expectedState,
				Running:      tc.expectedRunning,
				Desired:      tc.expectedDesired,
			}
			if services[0] != expectedService {
				t.Errorf("expected %+v, got %+v", expectedService, services[0])
			}
		})
	}
}
