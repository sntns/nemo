package swarm

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/moby/moby/api/types/swarm"
	"github.com/moby/moby/client"

	"github.com/sntns/nemo/next/pkg/docker"
	"github.com/sntns/nemo/next/pkg/event"
)

// jobPoll is what the manager answers at one poll of a job.
type jobPoll struct {
	tasks []swarm.Task
	nodes []swarm.Node
}

// jobDocker is the Docker of a manager on which a job runs. It answers its last poll
// again and again.
type jobDocker struct {
	client.APIClient
	polls     []jobPoll
	pollCount int
}

func (d *jobDocker) currentPoll() jobPoll {
	return d.polls[min(d.pollCount, len(d.polls)-1)]
}

func (d *jobDocker) TaskList(context.Context, client.TaskListOptions) (client.TaskListResult, error) {
	return client.TaskListResult{Items: d.currentPoll().tasks}, nil
}

func (d *jobDocker) NodeList(context.Context, client.NodeListOptions) (client.NodeListResult, error) {
	nodes := d.currentPoll().nodes
	d.pollCount++
	return client.NodeListResult{Items: nodes}, nil
}

func TestWaitForNodeJob(t *testing.T) {
	newNode := func(nodeID string, availability swarm.NodeAvailability, state swarm.NodeState) swarm.Node {
		return swarm.Node{
			ID:     nodeID,
			Spec:   swarm.NodeSpec{Availability: availability},
			Status: swarm.NodeStatus{State: state},
		}
	}
	newTask := func(nodeID string, state swarm.TaskState) swarm.Task {
		return swarm.Task{NodeID: nodeID, Status: swarm.TaskStatus{State: state}}
	}
	firstNode := newNode("n1", swarm.NodeAvailabilityActive, swarm.NodeStateReady)
	readyNodes := []swarm.Node{firstNode, newNode("n2", swarm.NodeAvailabilityActive, swarm.NodeStateReady)}
	drainedNodes := []swarm.Node{firstNode, newNode("n2", swarm.NodeAvailabilityDrain, swarm.NodeStateReady)}
	pausedNodes := []swarm.Node{firstNode, newNode("n2", swarm.NodeAvailabilityPause, swarm.NodeStateReady)}
	downNodes := []swarm.Node{firstNode, newNode("n2", swarm.NodeAvailabilityActive, swarm.NodeStateDown)}
	runningPoll := jobPoll{
		tasks: []swarm.Task{newTask("n1", swarm.TaskStateComplete), newTask("n2", swarm.TaskStateRunning)},
		nodes: readyNodes,
	}

	tests := []struct {
		name          string
		polls         []jobPoll
		expectedError string
	}{
		{
			name: "every task completes",
			polls: []jobPoll{
				{nodes: readyNodes},
				runningPoll,
				{tasks: []swarm.Task{newTask("n1", swarm.TaskStateComplete), newTask("n2", swarm.TaskStateComplete)}, nodes: readyNodes},
			},
		},
		{
			name: "a node goes down",
			polls: []jobPoll{
				runningPoll,
				{tasks: runningPoll.tasks, nodes: downNodes},
			},
			expectedError: "node vm2 went down while nemo was working on it",
		},
		{
			name: "a node is drained: Swarm stops its task",
			polls: []jobPoll{
				runningPoll,
				{tasks: runningPoll.tasks, nodes: drainedNodes},
				{tasks: []swarm.Task{newTask("n1", swarm.TaskStateComplete), newTask("n2", swarm.TaskStateShutdown)}, nodes: drainedNodes},
			},
			expectedError: "node vm2 stopped accepting tasks while nemo was working on it",
		},
		{
			name: "a node is paused before its task starts",
			polls: []jobPoll{
				{tasks: []swarm.Task{newTask("n1", swarm.TaskStateComplete), newTask("n2", swarm.TaskStatePending)}, nodes: pausedNodes},
			},
			expectedError: "node vm2 stopped accepting tasks while nemo was working on it",
		},
		{
			name: "a node is paused while its task runs: the task completes",
			polls: []jobPoll{
				{tasks: runningPoll.tasks, nodes: pausedNodes},
				{tasks: []swarm.Task{newTask("n1", swarm.TaskStateComplete), newTask("n2", swarm.TaskStateComplete)}, nodes: pausedNodes},
			},
		},
		{
			name: "a node leaves the Swarm",
			polls: []jobPoll{
				runningPoll,
				{tasks: []swarm.Task{newTask("n1", swarm.TaskStateComplete)}, nodes: []swarm.Node{firstNode}},
			},
			expectedError: "node vm2 stopped accepting tasks while nemo was working on it",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				cluster := &Orchestrator{
					stackName:    "shop",
					dockerClient: docker.New(&jobDocker{polls: tc.polls}),
					events:       event.Discard,
				}
				ctx, cancel := context.WithTimeout(t.Context(), time.Hour)
				defer cancel()

				err := cluster.waitForNodeJob(ctx, "job", map[string]string{"n1": "vm1", "n2": "vm2"})

				if tc.expectedError == "" {
					if err != nil {
						t.Fatal(err)
					}
					return
				}
				if err == nil || err.Error() != tc.expectedError {
					t.Errorf("expected the error %q, got %v", tc.expectedError, err)
				}
			})
		})
	}
}
