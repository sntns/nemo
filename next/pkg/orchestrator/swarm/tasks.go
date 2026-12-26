package swarm

import (
	"context"
	"fmt"
	"time"

	"github.com/moby/moby/api/types/swarm"
	"github.com/moby/moby/client"

	"github.com/sntns/nemo/next/pkg/event"
)

const (
	// defaultStopGracePeriod is the time that Docker gives a container to stop
	// when its service does not set one.
	defaultStopGracePeriod = 10 * time.Second
	// nodeStopMargin is the time that a node may take in addition to the grace
	// period.
	nodeStopMargin = 30 * time.Second
)

// waitForStoppingTasksOnNetwork waits until the tasks that are stopping on a
// network have ended. It ignores the tasks of a node that is down: the node stops
// them when it is back.
func (cluster *Orchestrator) waitForStoppingTasksOnNetwork(ctx context.Context, allServices []swarm.Service, networkName, networkID string) (waitError error) {
	// endStep does nothing until the step starts, at the first task to wait for.
	endStep := func(error) {}
	defer func() { endStep(waitError) }()

	var deadline time.Time
	for {
		tasks, err := cluster.listSwarmTasks(ctx, client.Filters{})
		if err != nil {
			return err
		}
		swarmNodes, err := cluster.listSwarmNodes(ctx)
		if err != nil {
			return err
		}
		var remainingTasks []swarm.Task
		for _, task := range tasks {
			isNodeDown := swarmNodes[task.NodeID].Status.State == swarm.NodeStateDown
			if isTaskOnNetwork(task, networkID) && isTaskStopping(task, allServices) && !hasTaskEnded(task) && !isNodeDown {
				remainingTasks = append(remainingTasks, task)
			}
		}
		if len(remainingTasks) == 0 {
			return nil
		}

		if deadline.IsZero() {
			deadline = time.Now().Add(getLongestStopGracePeriod(remainingTasks) + nodeStopMargin)
			endStep = event.StartStep(cluster.events, event.Event{
				NodeID:   "network:" + networkName,
				Resource: "tasks",
				Action:   event.ActionStop,
				Text:     fmt.Sprintf("%d still running", len(remainingTasks)),
			})
		}
		if time.Now().After(deadline) {
			hostname := swarmNodes[remainingTasks[0].NodeID].Description.Hostname
			return fmt.Errorf("task %s did not stop in time on node %s and still uses network %s", remainingTasks[0].ID, hostname, networkName)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(pollInterval):
		}
	}
}

// waitForTasksOfStoppedServices waits until all the tasks of the given services
// have ended, before nemo takes these services off a network. It ignores the
// tasks of a node that is down: the node stops them when it is back.
func (cluster *Orchestrator) waitForTasksOfStoppedServices(ctx context.Context, stoppedServices []swarm.Service, networkName string) (waitError error) {
	// endStep does nothing until the step starts, at the first task to wait for.
	endStep := func(error) {}
	defer func() { endStep(waitError) }()

	isServiceStopped := map[string]bool{}
	for _, service := range stoppedServices {
		isServiceStopped[service.ID] = true
	}
	var deadline time.Time
	for {
		tasks, err := cluster.listSwarmTasks(ctx, cluster.stackLabelFilter())
		if err != nil {
			return err
		}
		swarmNodes, err := cluster.listSwarmNodes(ctx)
		if err != nil {
			return err
		}
		var remainingTasks []swarm.Task
		for _, task := range tasks {
			isNodeDown := swarmNodes[task.NodeID].Status.State == swarm.NodeStateDown
			if isServiceStopped[task.ServiceID] && !hasTaskEnded(task) && !isNodeDown {
				remainingTasks = append(remainingTasks, task)
			}
		}
		if len(remainingTasks) == 0 {
			return nil
		}

		if deadline.IsZero() {
			deadline = time.Now().Add(getLongestStopGracePeriod(remainingTasks) + nodeStopMargin)
			endStep = event.StartStep(cluster.events, event.Event{
				NodeID:   "network:" + networkName,
				Resource: "tasks",
				Action:   event.ActionStop,
				Text:     fmt.Sprintf("%d still running", len(remainingTasks)),
			})
		}
		if time.Now().After(deadline) {
			hostname := swarmNodes[remainingTasks[0].NodeID].Description.Hostname
			return fmt.Errorf("task %s did not stop in time on node %s and still uses network %s", remainingTasks[0].ID, hostname, networkName)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(pollInterval):
		}
	}
}

// waitForStoppingTasksOfStack waits until the tasks of the stack that are
// stopping have ended, before nemo removes a volume or an image. planNodeID is
// the node of that removal in the plan. It ignores the tasks of a node that is
// down: the node stops them when it is back.
func (cluster *Orchestrator) waitForStoppingTasksOfStack(ctx context.Context, allServices []swarm.Service, planNodeID string) (waitError error) {
	// endStep does nothing until the step starts, at the first task to wait for.
	endStep := func(error) {}
	defer func() { endStep(waitError) }()

	var deadline time.Time
	for {
		tasks, err := cluster.listSwarmTasks(ctx, cluster.stackLabelFilter())
		if err != nil {
			return err
		}
		swarmNodes, err := cluster.listSwarmNodes(ctx)
		if err != nil {
			return err
		}
		var remainingTasks []swarm.Task
		for _, task := range tasks {
			isNodeDown := swarmNodes[task.NodeID].Status.State == swarm.NodeStateDown
			if isTaskStopping(task, allServices) && !hasTaskEnded(task) && !isNodeDown {
				remainingTasks = append(remainingTasks, task)
			}
		}
		if len(remainingTasks) == 0 {
			return nil
		}

		if deadline.IsZero() {
			deadline = time.Now().Add(getLongestStopGracePeriod(remainingTasks) + nodeStopMargin)
			endStep = event.StartStep(cluster.events, event.Event{
				NodeID:   planNodeID,
				Resource: "tasks",
				Action:   event.ActionStop,
				Text:     fmt.Sprintf("%d still running", len(remainingTasks)),
			})
		}
		if time.Now().After(deadline) {
			hostname := swarmNodes[remainingTasks[0].NodeID].Description.Hostname
			return fmt.Errorf("task %s of the stack did not stop in time on node %s", remainingTasks[0].ID, hostname)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(pollInterval):
		}
	}
}

func isTaskOnNetwork(task swarm.Task, networkID string) bool {
	for _, attachment := range task.NetworksAttachments {
		if attachment.Network.ID == networkID {
			return true
		}
	}
	return false
}

// isTaskStopping reports whether Swarm is stopping a task, or is about to. After
// the removal of a service, it takes a moment before the state of its tasks shows
// it, so a task without a service is stopping too.
func isTaskStopping(task swarm.Task, allServices []swarm.Service) bool {
	if task.DesiredState == swarm.TaskStateShutdown || task.DesiredState == swarm.TaskStateRemove {
		return true
	}
	for _, service := range allServices {
		if service.ID == task.ServiceID {
			return false
		}
	}
	return true
}

// hasTaskEnded reports whether a task has ended for good.
func hasTaskEnded(task swarm.Task) bool {
	switch task.Status.State {
	case swarm.TaskStateComplete,
		swarm.TaskStateShutdown,
		swarm.TaskStateFailed,
		swarm.TaskStateRejected,
		swarm.TaskStateRemove,
		swarm.TaskStateOrphaned:
		return true
	default:
		return false
	}
}

func getLongestStopGracePeriod(tasks []swarm.Task) time.Duration {
	longestStopGracePeriod := defaultStopGracePeriod
	for _, task := range tasks {
		containerSpec := task.Spec.ContainerSpec
		if containerSpec != nil && containerSpec.StopGracePeriod != nil {
			longestStopGracePeriod = max(longestStopGracePeriod, *containerSpec.StopGracePeriod)
		}
	}
	return longestStopGracePeriod
}
