package swarm

import (
	"testing"
	"time"

	"github.com/moby/moby/api/types/registry"
	"github.com/moby/moby/api/types/swarm"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/installer"
)

func TestConvergeService(t *testing.T) {
	previousStart := time.Now()
	runningTask := newTask(swarm.TaskStateRunning, swarm.TaskStateRunning)
	runningTask.ID = "running"
	runningTask.Slot = 1
	failedTask := newFailedTask(1, swarm.TaskStateShutdown)
	failedTask.ID = "failed"
	logins := installer.Logins{
		"docker.io": registry.AuthConfig{Username: "bot", Password: "s3cret"},
	}

	testCases := map[string]struct {
		installed      bool
		change         func(*swarm.Service)
		forceRecreate  bool
		logins         installer.Logins
		tasks          []swarm.Task
		expectedCalls  []string
		expectedUpdate serviceUpdate
	}{
		"no service": {
			installed:      false,
			expectedCalls:  []string{"create shop_web"},
			expectedUpdate: serviceUpdate{hasChanged: true},
		},
		"a service that did not change": {
			installed:      true,
			tasks:          []swarm.Task{runningTask},
			expectedCalls:  nil,
			expectedUpdate: serviceUpdate{},
		},
		"a service that did not change, and a login": {
			installed:      true,
			logins:         logins,
			tasks:          []swarm.Task{runningTask},
			expectedCalls:  []string{"update web with a login"},
			expectedUpdate: serviceUpdate{},
		},
		"a service that a stopped gill was updating": {
			installed: true,
			change: func(service *swarm.Service) {
				service.UpdateStatus = &swarm.UpdateStatus{State: swarm.UpdateStateUpdating}
			},
			tasks:          []swarm.Task{runningTask},
			expectedCalls:  nil,
			expectedUpdate: serviceUpdate{hasChanged: true},
		},
		"a service of another image": {
			installed: true,
			change: func(service *swarm.Service) {
				service.Spec.TaskTemplate.ContainerSpec.Image = "nginx:0"
				service.UpdateStatus = &swarm.UpdateStatus{
					State:     swarm.UpdateStateCompleted,
					StartedAt: &previousStart,
				}
			},
			tasks:         []swarm.Task{runningTask, failedTask},
			expectedCalls: []string{"update web"},
			expectedUpdate: serviceUpdate{
				hasChanged:        true,
				previousStartedAt: previousStart,
				endedTaskIDs:      map[string]bool{"failed": true},
			},
		},
		"a service that a person has restarted": {
			installed:     true,
			forceRecreate: true,
			tasks:         []swarm.Task{runningTask},
			expectedCalls: []string{"update web and restart it"},
			expectedUpdate: serviceUpdate{
				hasChanged:   true,
				endedTaskIDs: map[string]bool{},
			},
		},
		"a service that Swarm gave up on": {
			installed:     true,
			tasks:         []swarm.Task{failedTask},
			expectedCalls: []string{"update web and restart it"},
			expectedUpdate: serviceUpdate{
				hasChanged:   true,
				endedTaskIDs: map[string]bool{"failed": true},
			},
		},
		"a service whose update Swarm paused": {
			installed: true,
			change: func(service *swarm.Service) {
				service.UpdateStatus = &swarm.UpdateStatus{State: swarm.UpdateStatePaused}
			},
			tasks:         []swarm.Task{runningTask},
			expectedCalls: []string{"update web and restart it"},
			expectedUpdate: serviceUpdate{
				hasChanged:   true,
				endedTaskIDs: map[string]bool{},
			},
		},
	}
	for name, testCase := range testCases {
		t.Run(name, func(t *testing.T) {
			project := newWebProject("site", nil)
			project.ForceRecreate = testCase.forceRecreate
			project.Logins = testCase.logins
			state := installState{
				specs:            newSpecs(t, project),
				existingServices: map[string]swarm.Service{},
			}
			if testCase.installed {
				existingService := swarm.Service{
					ID:   "web",
					Spec: *newSpecs(t, project).services["web"],
				}
				applySwarmChanges(&existingService.Spec)
				if testCase.change != nil {
					testCase.change(&existingService)
				}
				state.existingServices["web"] = existingService
			}
			dockerEngine := &fakeDocker{
				getTasks: func(bool) []swarm.Task { return testCase.tasks },
			}
			deployer := newDeployer(dockerEngine, event.Discard)

			_, update, err := deployer.convergeService(t.Context(), project, "web", state)

			require.NoError(t, err)
			assert.Equal(t, testCase.expectedCalls, dockerEngine.calls)
			assert.Equal(t, testCase.expectedUpdate, update)
		})
	}
}

func TestGetServiceMode(t *testing.T) {
	testCases := map[string]struct {
		mode     swarm.ServiceMode
		expected string
	}{
		"replicated": {
			mode:     swarm.ServiceMode{Replicated: &swarm.ReplicatedService{}},
			expected: "replicated",
		},
		"global": {
			mode:     swarm.ServiceMode{Global: &swarm.GlobalService{}},
			expected: "global",
		},
		"replicated job": {
			mode:     swarm.ServiceMode{ReplicatedJob: &swarm.ReplicatedJob{}},
			expected: "replicated-job",
		},
		"global job": {
			mode:     swarm.ServiceMode{GlobalJob: &swarm.GlobalJob{}},
			expected: "global-job",
		},
		"Swarm's default": {
			mode:     swarm.ServiceMode{},
			expected: "replicated",
		},
	}
	for name, testCase := range testCases {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, testCase.expected, getServiceMode(swarm.ServiceSpec{Mode: testCase.mode}))
		})
	}
}
