package swarm

import (
	"cmp"
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/moby/moby/api/types/swarm"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sntns/nemo/next/pkg/event"
)

func TestRemoveNetwork(t *testing.T) {
	attachedService := newReplicatedService(1, 1)
	attachedService.Spec.TaskTemplate.Networks = []swarm.NetworkAttachmentConfig{{Target: "4f2a"}}
	otherService := newReplicatedService(1, 1)
	otherService.Spec.TaskTemplate.Networks = []swarm.NetworkAttachmentConfig{{Target: "0b1c"}}

	testCases := map[string]struct {
		networkUses       int
		service           *swarm.Service
		listServicesError error
		timeout           time.Duration
		expectedStatus    event.Status
		expectedText      string
		expectedRemovals  int
	}{
		"a network that nothing uses": {
			networkUses:      0,
			service:          nil,
			expectedStatus:   event.Done,
			expectedText:     "removed",
			expectedRemovals: 1,
		},
		"a network that Swarm releases later": {
			networkUses:      2,
			service:          &otherService,
			expectedStatus:   event.Done,
			expectedText:     "removed",
			expectedRemovals: 3,
		},
		"a network that a service is on": {
			networkUses:      2,
			service:          &attachedService,
			expectedStatus:   event.Unchanged,
			expectedText:     "kept, still in use",
			expectedRemovals: 1,
		},
		"a network that Swarm never releases": {
			networkUses:      100,
			service:          nil,
			expectedStatus:   event.Unchanged,
			expectedText:     "kept, still in use",
			expectedRemovals: 32,
		},
		"a network, when the services cannot be listed": {
			networkUses:       2,
			listServicesError: errors.New("no leader"),
			expectedStatus:    event.Unchanged,
			expectedText:      "kept: nemo could not check whether the network is still in use",
			expectedRemovals:  1,
		},
		"a network that Swarm had not released when the time ran out": {
			networkUses:      100,
			timeout:          1500 * time.Millisecond,
			expectedStatus:   event.Unchanged,
			expectedText:     "kept: nemo could not check whether the network is still in use",
			expectedRemovals: 2,
		},
	}
	for name, testCase := range testCases {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dockerEngine := &fakeDocker{
					networkUses:       testCase.networkUses,
					getService:        func() *swarm.Service { return testCase.service },
					listServicesError: testCase.listServicesError,
				}
				var events event.Recorder
				deployer := newDeployer(dockerEngine, &events)

				ctx, cancel := context.WithTimeout(t.Context(), cmp.Or(testCase.timeout, time.Hour))
				defer cancel()

				require.NoError(t, deployer.removeNetwork(ctx, newExistingNetwork()))

				assert.Len(t, dockerEngine.calls, testCase.expectedRemovals)
				emitted := events.Events()
				require.Len(t, emitted, 1)
				assert.Equal(t, "network:shop_default", emitted[0].Resource)
				assert.Equal(t, testCase.expectedStatus, emitted[0].Status)
				assert.Equal(t, testCase.expectedText, emitted[0].Text)
			})
		})
	}
}

// If the removal of the services fails, no step stays at "stopping".
func TestRemoveServicesFailure(t *testing.T) {
	runningTask := newTask(swarm.TaskStateRunning, swarm.TaskStateRunning)
	runningTask.ServiceID = "web"
	runningTask.NodeID = "node"

	testCases := map[string]struct {
		listNodesError     error
		removeServiceError error
		expectedError      string
		expectedText       string
	}{
		"a service that Swarm does not remove": {
			removeServiceError: errors.New("no leader"),
			expectedError:      "removing service shop_web: no leader",
			expectedText:       "removing service shop_web: no leader",
		},
		"nodes that cannot be listed": {
			listNodesError: errors.New("no leader"),
			expectedError:  "listing nodes: no leader",
			expectedText:   "listing nodes: no leader",
		},
		"a task that does not end": {
			expectedError: "still waiting for service web to stop: context deadline exceeded",
			expectedText:  "still waiting for service web to stop: context deadline exceeded",
		},
	}
	for name, testCase := range testCases {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				project := newWebProject("site", nil)
				existingService := swarm.Service{
					ID:   "web",
					Spec: *newSpecs(t, project).services["web"],
				}
				dockerEngine := &fakeDocker{
					getTasks:           func(bool) []swarm.Task { return []swarm.Task{runningTask} },
					listNodesError:     testCase.listNodesError,
					removeServiceError: testCase.removeServiceError,
				}
				var events event.Recorder
				deployer := newDeployer(dockerEngine, &events)
				ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
				defer cancel()

				err := deployer.removeServices(ctx, project, map[string]swarm.Service{"web": existingService})

				require.EqualError(t, err, testCase.expectedError)
				emitted := events.Events()
				lastEvent := emitted[len(emitted)-1]
				assert.Equal(t, "service:web", lastEvent.Resource)
				assert.Equal(t, event.Failed, lastEvent.Status)
				assert.Equal(t, testCase.expectedText, lastEvent.Text)
			})
		})
	}
}
