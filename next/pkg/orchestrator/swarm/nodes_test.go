package swarm_test

import (
	"errors"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	api "github.com/moby/moby/api/types/swarm"
	"github.com/moby/moby/api/types/volume"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/orchestrator/swarm"
	"github.com/sntns/nemo/next/pkg/plugin"
	"github.com/sntns/nemo/next/pkg/target"
)

func newNode(id, hostname string, availability api.NodeAvailability, state api.NodeState) api.Node {
	return api.Node{
		ID:          id,
		Spec:        api.NodeSpec{Availability: availability},
		Description: api.NodeDescription{Hostname: hostname},
		Status:      api.NodeStatus{State: state},
	}
}

func TestListVolumes(t *testing.T) {
	docker := &managerDocker{
		nodes: []api.Node{
			newNode("n1", "vm1", api.NodeAvailabilityActive, api.NodeStateReady),
			newNode("n2", "vm2", api.NodeAvailabilityActive, api.NodeStateReady),
			newNode("n3", "vm3", api.NodeAvailabilityDrain, api.NodeStateReady),
		},
		jobOutput: `{"nodeId":"n1","volumes":{"shop_shared":"","shop_db":"api"}}
{"nodeId":"n2","volumes":{"shop_shared":"api","shop_left":"old"}}
`,
	}
	events := &event.Recorder{}

	volumes, err := openManager(t, docker, events).ListVolumes(t.Context())

	if err != nil {
		t.Fatal(err)
	}
	expectedVolumes := []target.VolumeSummary{
		{Name: "shop_db", Installation: "api"},
		{Name: "shop_left", Installation: "old"},
		{Name: "shop_shared"},
	}
	if !slices.Equal(volumes, expectedVolumes) {
		t.Errorf("expected the volumes %+v, got %+v", expectedVolumes, volumes)
	}
	hasWarning := slices.ContainsFunc(events.Events(), func(e event.Event) bool {
		return e.Kind == event.Warning && strings.Contains(e.Text, "node vm3 does not accept tasks now")
	})
	if !hasWarning {
		t.Errorf("expected a warning about the node that does not answer, got %+v", events.Events())
	}
}

// The Docker of the manager answers directly, unless the job runs on the manager.
func TestListVolumesOfManager(t *testing.T) {
	const managerResponse = `{"nodeId":"n1","volumes":{"from_job":""}}` + "\n"
	const workerResponse = `{"nodeId":"n2","volumes":{"of_worker":""}}` + "\n"
	tests := []struct {
		name                string
		managerAvailability api.NodeAvailability
		workerAvailability  api.NodeAvailability
		jobOutput           string
		expectedVolumes     []string
	}{
		{
			name:                "the manager and a worker accept tasks",
			managerAvailability: api.NodeAvailabilityActive,
			workerAvailability:  api.NodeAvailabilityActive,
			jobOutput:           managerResponse + workerResponse,
			expectedVolumes:     []string{"from_job", "of_worker"},
		},
		{
			name:                "only the manager accepts tasks",
			managerAvailability: api.NodeAvailabilityActive,
			workerAvailability:  api.NodeAvailabilityDrain,
			expectedVolumes:     []string{"from_call"},
		},
		{
			name:                "only the worker accepts tasks",
			managerAvailability: api.NodeAvailabilityDrain,
			workerAvailability:  api.NodeAvailabilityActive,
			jobOutput:           workerResponse,
			expectedVolumes:     []string{"from_call", "of_worker"},
		},
		{
			name:                "no node accepts tasks",
			managerAvailability: api.NodeAvailabilityDrain,
			workerAvailability:  api.NodeAvailabilityPause,
			expectedVolumes:     []string{"from_call"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			docker := &managerDocker{
				nodes: []api.Node{
					newNode("n1", "vm1", tc.managerAvailability, api.NodeStateReady),
					newNode("n2", "vm2", tc.workerAvailability, api.NodeStateReady),
				},
				volumes:   []volume.Volume{{Name: "from_call"}},
				jobOutput: tc.jobOutput,
			}
			volumes, err := openManager(t, docker, nil).ListVolumes(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			var volumeNames []string
			for _, volumeSummary := range volumes {
				volumeNames = append(volumeNames, volumeSummary.Name)
			}
			if !slices.Equal(volumeNames, tc.expectedVolumes) {
				t.Errorf("expected the volumes %q, got %q", tc.expectedVolumes, volumeNames)
			}
			hasJob := len(docker.changes) > 0
			mustHaveJob := tc.jobOutput != ""
			if hasJob != mustHaveJob {
				t.Errorf("expected a job: %t, got the changes %q", mustHaveJob, docker.changes)
			}
		})
	}
}

func TestRemoveVolume(t *testing.T) {
	const downError = "node vm3 is down and may still have volume shop_data: try again when the node is back"
	tests := []struct {
		name           string
		jobOutput      string
		thirdNodeState api.NodeState
		expectedKind   error
		expectedError  string
	}{
		{
			name:           "from every node",
			jobOutput:      `{"nodeId":"n1"}` + "\n" + `{"nodeId":"n2"}` + "\n",
			thirdNodeState: api.NodeStateReady,
		},
		{
			name:           "in use on a node",
			jobOutput:      `{"nodeId":"n1"}` + "\n" + `{"nodeId":"n2","errorCode":"in use","error":"volume shop_data is in use"}` + "\n",
			thirdNodeState: api.NodeStateReady,
			expectedKind:   errdefs.ErrConflict,
			expectedError:  "node vm2: volume shop_data is in use",
		},
		{
			name:           "not owned on a node",
			jobOutput:      `{"nodeId":"n1","errorCode":"in use","error":"volume shop_data is in use"}` + "\n" + `{"nodeId":"n2","errorCode":"not owned","error":"volume shop_data does not belong to stack shop"}` + "\n",
			thirdNodeState: api.NodeStateReady,
			expectedKind:   errdefs.ErrPrecondition,
			expectedError:  "node vm1: volume shop_data is in use\nnode vm2: volume shop_data does not belong to stack shop",
		},
		{
			name:           "in use on a node, with a node that is down",
			jobOutput:      `{"nodeId":"n1"}` + "\n" + `{"nodeId":"n2","errorCode":"in use","error":"volume shop_data is in use"}` + "\n",
			thirdNodeState: api.NodeStateDown,
			expectedError:  "node vm2: volume shop_data is in use\n" + downError,
		},
		{
			name:           "with a node that is down",
			jobOutput:      `{"nodeId":"n1"}` + "\n" + `{"nodeId":"n2"}` + "\n",
			thirdNodeState: api.NodeStateDown,
			expectedError:  downError,
		},
		{
			name:           "with a node that says nothing",
			jobOutput:      `{"nodeId":"n1"}` + "\npanic: no socket\n",
			thirdNodeState: api.NodeStateReady,
			expectedError:  "removing volume shop_data: the program that nemo runs on the nodes gave no result on vm2: {\"nodeId\":\"n1\"}\npanic: no socket",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			docker := &managerDocker{
				nodes: []api.Node{
					newNode("n1", "vm1", api.NodeAvailabilityActive, api.NodeStateReady),
					newNode("n2", "vm2", api.NodeAvailabilityActive, api.NodeStateReady),
					newNode("n3", "vm3", api.NodeAvailabilityDrain, tc.thirdNodeState),
				},
				jobOutput: tc.jobOutput,
			}

			err := openManager(t, docker, nil).RemoveVolume(t.Context(), "shop_data")

			if len(docker.changes) != 3 {
				t.Errorf("expected the removal, the creation and the removal of a job, got %q", docker.changes)
			}
			if tc.expectedError == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil {
				t.Fatal("expected an error, got none")
			}
			if err.Error() != tc.expectedError {
				t.Errorf("expected the error %q, got %q", tc.expectedError, err)
			}
			if tc.expectedKind != nil && !errors.Is(err, tc.expectedKind) {
				t.Errorf("expected %v, got %v", tc.expectedKind, err)
			}
			if tc.expectedKind != errdefs.ErrConflict && errdefs.IsConflict(err) {
				t.Errorf("expected no errdefs.ErrConflict, because a failure is not a volume in use, got %v", err)
			}
		})
	}
}

// Without an image of gill, nemo only reaches the manager.
func TestRemoveVolumeWithoutInstallerImage(t *testing.T) {
	docker := &managerDocker{
		nodes: []api.Node{
			newNode("n1", "vm1", api.NodeAvailabilityActive, api.NodeStateReady),
			newNode("n2", "vm2", api.NodeAvailabilityActive, api.NodeStateReady),
		},
	}
	server := httptest.NewServer(docker)
	defer server.Close()
	cluster, err := swarm.Open(plugin.Config{
		Stack:    "shop",
		Endpoint: target.Endpoint{Host: "tcp://" + server.Listener.Addr().String()},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cluster.Close() }()

	err = cluster.(*swarm.Orchestrator).RemoveVolume(t.Context(), "shop_data")

	const expectedError = "removing volume shop_data: cannot reach the volumes and the images of nodes vm1, vm2: nemo has to run an installer image there, but the records of stack shop have no bundle built by nemo"
	if err == nil || err.Error() != expectedError {
		t.Errorf("expected the error %q, got %v", expectedError, err)
	}
	if !errors.Is(err, errdefs.ErrPrecondition) {
		t.Errorf("expected errdefs.ErrPrecondition, got %v", err)
	}
}

// Until the tasks that are leaving a network have ended, a node keeps it.
func TestRemoveNetwork(t *testing.T) {
	onNetwork := []api.NetworkAttachment{{Network: api.Network{ID: "former"}}}
	docker := &managerDocker{
		nodes: []api.Node{
			newNode("n1", "vm1", api.NodeAvailabilityActive, api.NodeStateReady),
			newNode("n2", "vm2", api.NodeAvailabilityActive, api.NodeStateDown),
		},
		tasks: []api.Task{
			{ID: "leaving", ServiceID: "gone", NodeID: "n1", NetworksAttachments: onNetwork, Status: api.TaskStatus{State: api.TaskStateRunning}},
			{ID: "on a node that is down", ServiceID: "gone", NodeID: "n2", NetworksAttachments: onNetwork, Status: api.TaskStatus{State: api.TaskStateRunning}},
			{ID: "ended", ServiceID: "gone", NodeID: "n1", NetworksAttachments: onNetwork, Status: api.TaskStatus{State: api.TaskStateShutdown}},
			{ID: "elsewhere", ServiceID: "gone", NodeID: "n1", Status: api.TaskStatus{State: api.TaskStateRunning}},
		},
		endingTaskPolls: 2,
	}
	events := &event.Recorder{}

	err := openManager(t, docker, events).RemoveNetwork(t.Context(), "shop_default")

	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(docker.changes, []string{"DELETE networks/former"}) {
		t.Errorf("expected only the removal of the network, got %q", docker.changes)
	}
	if docker.endingTaskPolls > 0 {
		t.Error("expected the network to be removed after the end of the tasks")
	}
	recordedEvents := events.Events()
	if len(recordedEvents) != 2 {
		t.Fatalf("expected the start and the end of a wait, got %+v", recordedEvents)
	}
	if recordedEvents[0].NodeID != "network:shop_default" || recordedEvents[0].Text != "1 still running" || recordedEvents[0].Status != event.Working {
		t.Errorf("expected the start of the wait for one task, got %+v", recordedEvents[0])
	}
	if recordedEvents[1].Status != event.Done {
		t.Errorf("expected the end of the wait, got %+v", recordedEvents[1])
	}
}
