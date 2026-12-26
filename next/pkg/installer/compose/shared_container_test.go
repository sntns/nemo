package compose

import (
	"slices"
	"testing"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/moby/moby/api/types/container"

	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/installer/compose/convert"
	"github.com/sntns/nemo/next/pkg/labels"
)

// A container that uses the namespace or the volumes of the container of another
// service cannot use those of the container that replaces it: it is replaced too. The
// loader of compose sets restart on the dependency only if it adds the dependency
// itself: here, a person wrote it.
func TestConvergeServiceThatSharesAContainer(t *testing.T) {
	const existingContainerID = "0000000000000000000000000000old0"
	const databaseContainerID = "00000000000000000000000000000db0"
	const formerContainerID = "0000000000000000000000000former0"
	recreatedCalls := []string{
		"create 000000000000_shop-web-1",
		"stop " + existingContainerID,
		"remove " + existingContainerID,
		"rename " + newContainerID + " shop-web-1",
		"start " + newContainerID,
	}

	testCases := map[string]struct {
		share         func(web *types.ServiceConfig)
		hostConfig    container.HostConfig
		expectedHost  container.HostConfig
		expectedCalls []string
	}{
		"the network of the same container": {
			share:         func(web *types.ServiceConfig) { web.NetworkMode = "service:database" },
			hostConfig:    container.HostConfig{NetworkMode: "container:" + databaseContainerID},
			expectedCalls: nil,
		},
		"the network of a container that was replaced": {
			share:         func(web *types.ServiceConfig) { web.NetworkMode = "service:database" },
			hostConfig:    container.HostConfig{NetworkMode: "container:" + formerContainerID},
			expectedHost:  container.HostConfig{NetworkMode: "container:" + databaseContainerID},
			expectedCalls: recreatedCalls,
		},
		"the ipc namespace of a container that was replaced": {
			share:         func(web *types.ServiceConfig) { web.Ipc = "service:database" },
			hostConfig:    container.HostConfig{IpcMode: "container:" + formerContainerID},
			expectedHost:  container.HostConfig{IpcMode: "container:" + databaseContainerID},
			expectedCalls: recreatedCalls,
		},
		"the pid namespace of a container that was replaced": {
			share:         func(web *types.ServiceConfig) { web.Pid = "service:database" },
			hostConfig:    container.HostConfig{PidMode: "container:" + formerContainerID},
			expectedHost:  container.HostConfig{PidMode: "container:" + databaseContainerID},
			expectedCalls: recreatedCalls,
		},
		"the volumes of the same container": {
			share:         func(web *types.ServiceConfig) { web.VolumesFrom = []string{"container:backup", "database:ro"} },
			hostConfig:    container.HostConfig{VolumesFrom: []string{"backup", databaseContainerID + ":ro"}},
			expectedCalls: nil,
		},
		"the volumes of a container that was replaced": {
			share:         func(web *types.ServiceConfig) { web.VolumesFrom = []string{"container:backup", "database:ro"} },
			hostConfig:    container.HostConfig{VolumesFrom: []string{"backup", formerContainerID + ":ro"}},
			expectedHost:  container.HostConfig{VolumesFrom: []string{"backup", databaseContainerID + ":ro"}},
			expectedCalls: recreatedCalls,
		},
	}
	for name, testCase := range testCases {
		t.Run(name, func(t *testing.T) {
			project := newWebProject(func(web *types.ServiceConfig, composeProject *types.Project) {
				web.Networks = nil
				web.DependsOn = types.DependsOnConfig{"database": {Condition: types.ServiceConditionHealthy}}
				testCase.share(web)
			})
			serviceSpec := newWebService(t, project)
			dockerEngine := &fakeDocker{
				inspectedContainers: map[string]container.InspectResponse{
					existingContainerID: {
						Config:     &container.Config{},
						HostConfig: &testCase.hostConfig,
					},
				},
			}
			deployer := newDeployer(dockerEngine, event.Discard)
			state := installState{
				specs: installationSpecs{services: map[string]*convert.ServiceSpec{"web": serviceSpec}},
				existingContainers: map[string][]container.Summary{
					"web": {
						{
							ID:     existingContainerID,
							State:  container.StateRunning,
							Labels: map[string]string{labels.Hash: serviceSpec.Hash, convert.NumberLabel: "1"},
						},
					},
				},
				firstContainerIDs: map[string]string{"database": databaseContainerID},
			}

			_, err := deployer.convergeService(t.Context(), project, "web", state)
			if err != nil {
				t.Fatal(err)
			}

			if !slices.Equal(dockerEngine.calls, testCase.expectedCalls) {
				t.Fatalf("expected the calls %q, got %q", testCase.expectedCalls, dockerEngine.calls)
			}
			if len(testCase.expectedCalls) == 0 {
				return
			}
			createdHost := dockerEngine.createdHosts[0]
			if createdHost.NetworkMode != testCase.expectedHost.NetworkMode {
				t.Errorf("expected the network mode %q, got %q", testCase.expectedHost.NetworkMode, createdHost.NetworkMode)
			}
			if createdHost.IpcMode != testCase.expectedHost.IpcMode {
				t.Errorf("expected the ipc mode %q, got %q", testCase.expectedHost.IpcMode, createdHost.IpcMode)
			}
			if createdHost.PidMode != testCase.expectedHost.PidMode {
				t.Errorf("expected the pid mode %q, got %q", testCase.expectedHost.PidMode, createdHost.PidMode)
			}
			if !slices.Equal(createdHost.VolumesFrom, testCase.expectedHost.VolumesFrom) {
				t.Errorf("expected the volumes from %q, got %q", testCase.expectedHost.VolumesFrom, createdHost.VolumesFrom)
			}
		})
	}
}
