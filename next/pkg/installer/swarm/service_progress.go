package swarm

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/moby/moby/api/types/swarm"
)

// serviceUpdate is what waitForService must know about the update of a service.
type serviceUpdate struct {
	// hasChanged is true if the service is changing: gill has just created or
	// updated it, or the update of a gill that was stopped is still running.
	hasChanged bool
	// previousStartedAt is the start of the update before this one. It is a time
	// of the clock of the manager, so it is only compared with other times of
	// that clock.
	previousStartedAt time.Time
	// endedTaskIDs has the tasks that had ended before the update. Swarm keeps
	// them for a while. If the service goes back to a former spec, its former
	// tasks would be taken for new ones.
	endedTaskIDs map[string]bool
}

// isCurrentUpdate reports whether an update status is that of this update, and
// not that of the update before.
func (update serviceUpdate) isCurrentUpdate(updateStatus *swarm.UpdateStatus) bool {
	if !update.hasChanged {
		return false
	}
	if updateStatus == nil || updateStatus.StartedAt == nil {
		return false
	}
	return updateStatus.StartedAt.After(update.previousStartedAt)
}

// listNewTasks returns the tasks without those that had ended before the update.
func (update serviceUpdate) listNewTasks(tasks []swarm.Task) []swarm.Task {
	newTasks := []swarm.Task{}
	for _, task := range tasks {
		if !update.endedTaskIDs[task.ID] {
			newTasks = append(newTasks, task)
		}
	}
	return newTasks
}

// serviceOutcome is what the start or the update of a service has come to.
type serviceOutcome string

const (
	// outcomeInProgress means that Swarm is still starting the tasks.
	outcomeInProgress serviceOutcome = "in progress"
	// outcomeReady means that all the tasks of the current spec run, or that they
	// have succeeded for a job.
	outcomeReady serviceOutcome = "ready"
	// outcomeRolledBack means that Swarm put the former spec back.
	outcomeRolledBack serviceOutcome = "rolled back"
	// outcomeStopped means that a task has ended and that the restart policy
	// does not start it again.
	outcomeStopped serviceOutcome = "stopped"
	// outcomePaused means that Swarm paused the update after a task failed, and
	// that tasks of the former spec still run.
	outcomePaused serviceOutcome = "paused"
)

// serviceProgress is how far a service is at one moment.
type serviceProgress struct {
	outcome serviceOutcome
	// updateMessage is the message of Swarm about an update that it rolled back
	// or paused.
	updateMessage string

	isJob        bool
	readyTasks   int64
	desiredTasks int64
	// phase is the state of the task that is the furthest from running. If a
	// task has failed, it is the reason of the last failure, while Swarm starts
	// it again. It is empty if there is no task yet.
	phase string
}

// formatTaskCount returns the number of tasks that are ready, such as "1/2
// running".
func (progress serviceProgress) formatTaskCount() string {
	if progress.isJob {
		return fmt.Sprintf("%d/%d completed", progress.readyTasks, progress.desiredTasks)
	}
	return fmt.Sprintf("%d/%d running", progress.readyTasks, progress.desiredTasks)
}

// formatTaskCountAndPhase returns the task count and the phase, such as "1/2
// running, preparing".
func (progress serviceProgress) formatTaskCountAndPhase() string {
	if progress.phase == "" {
		return progress.formatTaskCount()
	}
	return progress.formatTaskCount() + ", " + progress.phase
}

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

// getServiceProgress computes how far a service is from its current tasks. For
// Swarm, a task with a health check is running only once it is healthy.
func getServiceProgress(existingService swarm.Service, tasks []swarm.Task, update serviceUpdate) serviceProgress {
	progress := serviceProgress{
		outcome: outcomeInProgress,
		isJob:   isJob(&existingService.Spec),
	}

	// Number of tasks
	runningTasks := int64(0)
	completedTasks := int64(0)
	taskNodeIDs := map[string]bool{}
	for _, task := range tasks {
		if isTaskRunning(task) {
			runningTasks++
		}
		if isTaskCompleted(task) {
			completedTasks++
		}
		taskNodeIDs[task.NodeID] = true
	}

	areAllTasksReady := false
	if existingService.Spec.Mode.ReplicatedJob != nil {
		progress.readyTasks = completedTasks
		progress.desiredTasks = 1
		if existingService.Spec.Mode.ReplicatedJob.TotalCompletions != nil {
			progress.desiredTasks = int64(*existingService.Spec.Mode.ReplicatedJob.TotalCompletions)
		}
		areAllTasksReady = completedTasks >= progress.desiredTasks
	} else if existingService.Spec.Mode.GlobalJob != nil {
		// The task of each node must succeed. There is no task yet when the job
		// starts.
		progress.readyTasks = completedTasks
		progress.desiredTasks = int64(len(taskNodeIDs))
		areAllTasksReady = len(tasks) > 0 && completedTasks >= progress.desiredTasks
	} else if existingService.ServiceStatus != nil {
		// The counts of Swarm include the tasks of the former spec. The service
		// is ready only if there are as many running tasks of the current spec.
		progress.readyTasks = int64(existingService.ServiceStatus.RunningTasks)
		progress.desiredTasks = int64(existingService.ServiceStatus.DesiredTasks)
		areAllTasksReady = progress.readyTasks == progress.desiredTasks && runningTasks == progress.desiredTasks
	}

	// Phase
	earliestStateIndex := len(taskStateOrder)
	for _, task := range tasks {
		stateIndex := slices.Index(taskStateOrder, task.Status.State)
		if stateIndex < 0 || stateIndex >= earliestStateIndex || !mustTaskRun(task) {
			continue
		}
		earliestStateIndex = stateIndex
		progress.phase = string(task.Status.State)
		if task.Status.Err != "" {
			progress.phase += ": " + task.Status.Err
		}
	}
	lastFailedTask := findLastFailedTask(tasks)
	if lastFailedTask != nil {
		progress.phase = "restarting: " + formatTaskError(*lastFailedTask)
	}

	// Outcome. What Swarm says of the update comes first: until the update ends,
	// the tasks that run may be those of the former spec.
	isUpdatePaused := false
	if update.isCurrentUpdate(existingService.UpdateStatus) {
		switch existingService.UpdateStatus.State {
		case swarm.UpdateStateUpdating:
			return progress
		case swarm.UpdateStateRollbackStarted, swarm.UpdateStateRollbackPaused, swarm.UpdateStateRollbackCompleted:
			progress.outcome = outcomeRolledBack
			progress.updateMessage = existingService.UpdateStatus.Message
			return progress
		case swarm.UpdateStatePaused:
			isUpdatePaused = true
		}
	}
	if hasStoppedReplica(existingService.Spec.Mode, tasks) {
		progress.outcome = outcomeStopped
		return progress
	}
	// A paused update is a success if all the tasks have the new spec: the
	// restart policy started the failed task again.
	if areAllTasksReady {
		progress.outcome = outcomeReady
		return progress
	}
	if isUpdatePaused {
		progress.outcome = outcomePaused
		progress.updateMessage = cmp.Or(existingService.UpdateStatus.Message, "paused")
	}
	return progress
}

// hasStoppedReplica reports whether Swarm has given up on a replica: its last
// task failed, or ended although it is not a job, and Swarm will not start
// another one. A replica is a slot of a replicated service, or a node of a
// global one. When a node is drained, Swarm stops its task, which is not a
// failure.
func hasStoppedReplica(mode swarm.ServiceMode, tasks []swarm.Task) bool {
	// Group the tasks by slot for a replicated service, because a task that has
	// just been created has no node yet. Group them by node for a global
	// service, whose tasks have no slot.
	tasksByReplica := map[string][]swarm.Task{}
	for _, task := range tasks {
		replica := fmt.Sprintf("slot %d", task.Slot)
		if mode.Global != nil || mode.GlobalJob != nil {
			replica = "node " + task.NodeID
		}
		tasksByReplica[replica] = append(tasksByReplica[replica], task)
	}

	isJob := mode.ReplicatedJob != nil || mode.GlobalJob != nil
	for _, replicaTasks := range tasksByReplica {
		if slices.ContainsFunc(replicaTasks, mustTaskRun) {
			continue
		}
		lastTask := slices.MaxFunc(replicaTasks, func(a, b swarm.Task) int {
			return a.CreatedAt.Compare(b.CreatedAt)
		})
		if isTaskFailed(lastTask) || (isTaskCompleted(lastTask) && !isJob) {
			return true
		}
	}
	return false
}

// findLastFailedTask returns the last task that failed, or nil.
func findLastFailedTask(tasks []swarm.Task) *swarm.Task {
	var lastFailedTask *swarm.Task
	for i := range tasks {
		if !isTaskFailed(tasks[i]) {
			continue
		}
		if lastFailedTask == nil || tasks[i].CreatedAt.After(lastFailedTask.CreatedAt) {
			lastFailedTask = &tasks[i]
		}
	}
	return lastFailedTask
}

// formatTaskError returns the reason that Swarm gives for the failure of a
// task, such as "non-zero exit (1)".
func formatTaskError(task swarm.Task) string {
	taskError := cmp.Or(task.Status.Err, string(task.Status.State))
	return strings.TrimPrefix(taskError, "task: ")
}

// mustTaskRun reports whether Swarm wants a task to run, or to complete.
func mustTaskRun(task swarm.Task) bool {
	switch task.DesiredState {
	case swarm.TaskStateShutdown, swarm.TaskStateRemove, swarm.TaskStateOrphaned:
		return false
	}
	return true
}

func isTaskRunning(task swarm.Task) bool {
	return task.Status.State == swarm.TaskStateRunning && task.DesiredState == swarm.TaskStateRunning
}

func isTaskCompleted(task swarm.Task) bool {
	return task.Status.State == swarm.TaskStateComplete
}

func isTaskFailed(task swarm.Task) bool {
	return task.Status.State == swarm.TaskStateFailed || task.Status.State == swarm.TaskStateRejected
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
