package swarm

import (
	"cmp"
	"context"
	"slices"

	"github.com/moby/moby/api/types/swarm"

	"github.com/sntns/nemo/next/pkg/labels"
	"github.com/sntns/nemo/next/pkg/orchestrator"
)

// taskStateOrder lists the states of a task that starts, in their order.
var taskStateOrder = []swarm.TaskState{
	swarm.TaskStateNew,
	swarm.TaskStatePending,
	swarm.TaskStateAssigned,
	swarm.TaskStateAccepted,
	swarm.TaskStatePreparing,
	swarm.TaskStateReady,
	swarm.TaskStateStarting,
	swarm.TaskStateRunning,
}

// ListServices returns the services of the stack, sorted by installation, then by
// name.
func (cluster *Orchestrator) ListServices(ctx context.Context) ([]orchestrator.Service, error) {
	foundServices, err := cluster.listSwarmServices(ctx, cluster.stackLabelFilter())
	if err != nil {
		return nil, err
	}
	// _up-to-date selects the tasks of the current version of each service.
	tasks, err := cluster.listSwarmTasks(ctx, cluster.stackLabelFilter().Add("_up-to-date", "true"))
	if err != nil {
		return nil, err
	}

	services := make([]orchestrator.Service, len(foundServices))
	for i, foundService := range foundServices {
		// Swarm counts a task with a health check as running only once it is
		// healthy. For a job, the tasks that completed are counted.
		mode := foundService.Spec.Mode
		status := foundService.ServiceStatus
		running := 0
		desired := 0
		switch {
		case status == nil:
		case mode.ReplicatedJob != nil:
			running = int(status.CompletedTasks)
			desired = 1
			if mode.ReplicatedJob.TotalCompletions != nil {
				desired = int(*mode.ReplicatedJob.TotalCompletions)
			}
		case mode.GlobalJob != nil:
			running = int(status.CompletedTasks)
			desired = int(status.CompletedTasks + status.DesiredTasks)
		default:
			running = int(status.RunningTasks)
			desired = int(status.DesiredTasks)
		}

		state := swarm.TaskStateRunning
		if mode.ReplicatedJob != nil || mode.GlobalJob != nil {
			state = swarm.TaskStateComplete
		}
		if running < desired {
			// The state shown is that of a task that failed. If no task failed,
			// it is that of the task that is the furthest from running.
			state = swarm.TaskStatePending
			earliestStep := len(taskStateOrder)
			for _, task := range tasks {
				if task.ServiceID != foundService.ID {
					continue
				}
				if task.Status.State == swarm.TaskStateFailed || task.Status.State == swarm.TaskStateRejected {
					state = task.Status.State
					break
				}
				step := slices.Index(taskStateOrder, task.Status.State)
				if step >= 0 && step < earliestStep {
					state = task.Status.State
					earliestStep = step
				}
			}
		}

		services[i] = orchestrator.Service{
			Installation: foundService.Spec.Labels[labels.Installation],
			Name:         cmp.Or(foundService.Spec.Labels[labels.Service], foundService.Spec.Name),
			State:        string(state),
			Running:      running,
			Desired:      desired,
		}
	}
	slices.SortFunc(services, func(a, b orchestrator.Service) int {
		return cmp.Or(
			cmp.Compare(a.Installation, b.Installation),
			cmp.Compare(a.Name, b.Name),
		)
	})
	return services, nil
}
