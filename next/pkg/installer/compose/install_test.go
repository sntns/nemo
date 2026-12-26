package compose

import (
	"slices"
	"testing"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"

	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/installer/compose/convert"
	"github.com/sntns/nemo/next/pkg/labels"
)

func TestConvergeService(t *testing.T) {
	const existingContainerID = "0000000000000000000000000000old0"
	const networkID = "4f2a"
	project := newWebProject(nil)
	service := newWebService(t, project)
	job := newWebService(t, project)
	job.IsJob = true

	newContainer := func(state container.ContainerState) *container.Summary {
		return &container.Summary{
			ID:    existingContainerID,
			State: state,
			Labels: map[string]string{
				labels.Hash:         service.Hash,
				convert.NumberLabel: "1",
			},
			NetworkSettings: &container.NetworkSettingsSummary{
				Networks: map[string]*network.EndpointSettings{
					"shop_default": {NetworkID: networkID},
				},
			},
		}
	}
	otherSpecContainer := newContainer(container.StateRunning)
	delete(otherSpecContainer.Labels, labels.Hash)
	detachedContainer := newContainer(container.StateRunning)
	detachedContainer.NetworkSettings = nil
	oldNetworkContainer := newContainer(container.StateExited)
	oldNetworkContainer.NetworkSettings.Networks["shop_default"].NetworkID = "0b1c"

	createdCalls := []string{
		"create shop-web-1",
		"start " + newContainerID,
	}
	startedCalls := []string{
		"start " + existingContainerID,
	}
	recreatedCalls := []string{
		"create 000000000000_shop-web-1",
		"stop " + existingContainerID,
		"remove " + existingContainerID,
		"rename " + newContainerID + " shop-web-1",
		"start " + newContainerID,
	}
	recreatedJobCalls := []string{
		"create 000000000000_shop-web-1",
		"stop " + existingContainerID,
		"remove " + existingContainerID + " and its volumes",
		"rename " + newContainerID + " shop-web-1",
		"start " + newContainerID,
	}

	testCases := map[string]struct {
		service           *convert.ServiceSpec
		existingContainer *container.Summary
		forceRecreate     bool
		expectedCalls     []string
	}{
		"no container": {
			service:       service,
			expectedCalls: createdCalls,
		},
		"a container that runs": {
			service:           service,
			existingContainer: newContainer(container.StateRunning),
			expectedCalls:     nil,
		},
		"a container that Docker restarts": {
			service:           service,
			existingContainer: newContainer(container.StateRestarting),
			expectedCalls:     nil,
		},
		"a container that is stopped": {
			service:           service,
			existingContainer: newContainer(container.StateExited),
			expectedCalls:     startedCalls,
		},
		"a container that never started": {
			service:           service,
			existingContainer: newContainer(container.StateCreated),
			expectedCalls:     recreatedCalls,
		},
		"a container of another spec": {
			service:           service,
			existingContainer: otherSpecContainer,
			expectedCalls:     recreatedCalls,
		},
		"a container off its network": {
			service:           service,
			existingContainer: detachedContainer,
			expectedCalls:     recreatedCalls,
		},
		"a container of a network that was made again": {
			service:           service,
			existingContainer: oldNetworkContainer,
			expectedCalls:     recreatedCalls,
		},
		"a container that a person has made again": {
			service:           service,
			existingContainer: newContainer(container.StateRunning),
			forceRecreate:     true,
			expectedCalls:     recreatedCalls,
		},
		"the container of a job that ended": {
			service:           job,
			existingContainer: newContainer(container.StateExited),
			expectedCalls:     recreatedJobCalls,
		},
		"the container of a job that still runs": {
			service:           job,
			existingContainer: newContainer(container.StateRunning),
			expectedCalls:     nil,
		},
	}
	for name, testCase := range testCases {
		t.Run(name, func(t *testing.T) {
			dockerEngine := &fakeDocker{}
			deployer := newDeployer(dockerEngine, event.Discard)
			testProject := *project
			testProject.ForceRecreate = testCase.forceRecreate
			state := installState{
				specs:      installationSpecs{services: map[string]*convert.ServiceSpec{"web": testCase.service}},
				networkIDs: map[string]string{"shop_default": networkID},
			}
			if testCase.existingContainer != nil {
				state.existingContainers = map[string][]container.Summary{
					"web": {*testCase.existingContainer},
				}
			}

			serviceContainers, err := deployer.convergeService(t.Context(), &testProject, "web", state)
			if err != nil {
				t.Fatal(err)
			}

			if !slices.Equal(dockerEngine.calls, testCase.expectedCalls) {
				t.Errorf("expected the calls %q, got %q", testCase.expectedCalls, dockerEngine.calls)
			}
			if len(serviceContainers) != 1 {
				t.Fatalf("expected 1 container, got %+v", serviceContainers)
			}
			expectedStart := len(testCase.expectedCalls) > 0
			if serviceContainers[0].hasChanged != expectedStart {
				t.Errorf("expected a change: %t, got %t", expectedStart, serviceContainers[0].hasChanged)
			}
		})
	}
}

// An install that was stopped may leave the container that it was making beside
// the one that it was replacing.
func TestConvergeServiceAfterAStoppedInstall(t *testing.T) {
	const oldContainerID = "0000000000000000000000000000old0"
	const unstartedContainerID = "00000000000000000000000000half0"
	project := newWebProject(nil)
	service := newWebService(t, project)
	containerLabels := map[string]string{
		labels.Hash:         service.Hash,
		convert.NumberLabel: "1",
	}
	networkSettings := &container.NetworkSettingsSummary{
		Networks: map[string]*network.EndpointSettings{
			"shop_default": {NetworkID: "4f2a"},
		},
	}
	state := installState{
		specs:      installationSpecs{services: map[string]*convert.ServiceSpec{"web": service}},
		networkIDs: map[string]string{"shop_default": "4f2a"},
		existingContainers: map[string][]container.Summary{
			"web": {
				{ID: unstartedContainerID, State: container.StateCreated, Labels: containerLabels, NetworkSettings: networkSettings},
				{ID: oldContainerID, State: container.StateRunning, Labels: containerLabels, NetworkSettings: networkSettings},
			},
		},
	}
	dockerEngine := &fakeDocker{}
	deployer := newDeployer(dockerEngine, event.Discard)

	serviceContainers, err := deployer.convergeService(t.Context(), project, "web", state)
	if err != nil {
		t.Fatal(err)
	}

	expectedContainers := []serviceContainer{{id: oldContainerID, hasChanged: false}}
	if !slices.Equal(serviceContainers, expectedContainers) {
		t.Errorf("expected %+v, got %+v", expectedContainers, serviceContainers)
	}
	expectedCalls := []string{"stop " + unstartedContainerID, "remove " + unstartedContainerID}
	if !slices.Equal(dockerEngine.calls, expectedCalls) {
		t.Errorf("expected the calls %q, got %q", expectedCalls, dockerEngine.calls)
	}
}
