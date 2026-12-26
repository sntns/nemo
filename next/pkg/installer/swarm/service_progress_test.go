package swarm

import (
	"testing"
	"time"

	"github.com/moby/moby/api/types/swarm"
	"github.com/stretchr/testify/assert"
)

func newTask(state, desiredState swarm.TaskState) swarm.Task {
	return swarm.Task{
		Status:       swarm.TaskStatus{State: state},
		DesiredState: desiredState,
	}
}

func newFailedTask(slot int, desiredState swarm.TaskState) swarm.Task {
	return swarm.Task{
		Slot:         slot,
		Status:       swarm.TaskStatus{State: swarm.TaskStateFailed, Err: "task: non-zero exit (1)"},
		DesiredState: desiredState,
	}
}

func newReplicatedService(runningTasks, desiredTasks uint64) swarm.Service {
	return swarm.Service{
		Spec: swarm.ServiceSpec{
			Mode: swarm.ServiceMode{Replicated: &swarm.ReplicatedService{}},
		},
		ServiceStatus: &swarm.ServiceStatus{
			RunningTasks: runningTasks,
			DesiredTasks: desiredTasks,
		},
	}
}

func newUpdatedService(runningTasks, desiredTasks uint64, updateStatus swarm.UpdateStatus) swarm.Service {
	service := newReplicatedService(runningTasks, desiredTasks)
	service.UpdateStatus = &updateStatus
	return service
}

func newReplicatedJob(totalCompletions uint64) swarm.Service {
	return swarm.Service{
		Spec: swarm.ServiceSpec{
			Mode: swarm.ServiceMode{
				ReplicatedJob: &swarm.ReplicatedJob{TotalCompletions: &totalCompletions},
			},
		},
	}
}

func TestGetServiceProgress(t *testing.T) {
	previousUpdate := time.Now()
	gillUpdate := previousUpdate.Add(time.Second)
	earlierUpdate := previousUpdate.Add(-time.Hour)
	update := serviceUpdate{hasChanged: true, previousStartedAt: previousUpdate}

	runningTask := newTask(swarm.TaskStateRunning, swarm.TaskStateRunning)
	startingTask := newTask(swarm.TaskStateStarting, swarm.TaskStateRunning)
	completeTask := newTask(swarm.TaskStateComplete, swarm.TaskStateComplete)
	globalService := swarm.Service{
		Spec: swarm.ServiceSpec{Mode: swarm.ServiceMode{Global: &swarm.GlobalService{}}},
	}
	globalServiceOnOneNode := swarm.Service{
		Spec:          swarm.ServiceSpec{Mode: swarm.ServiceMode{Global: &swarm.GlobalService{}}},
		ServiceStatus: &swarm.ServiceStatus{RunningTasks: 1, DesiredTasks: 1},
	}
	globalJob := swarm.Service{
		Spec: swarm.ServiceSpec{Mode: swarm.ServiceMode{GlobalJob: &swarm.GlobalJob{}}},
	}

	testCases := map[string]struct {
		service               swarm.Service
		tasks                 []swarm.Task
		expectedOutcome       serviceOutcome
		expectedUpdateMessage string
	}{
		"all running": {
			service:         newReplicatedService(2, 2),
			tasks:           []swarm.Task{runningTask, runningTask},
			expectedOutcome: outcomeReady,
		},
		"one still starting": {
			service:         newReplicatedService(1, 2),
			tasks:           []swarm.Task{runningTask, startingTask},
			expectedOutcome: outcomeInProgress,
		},
		"old task still runs": {
			service:         newReplicatedService(2, 1),
			tasks:           []swarm.Task{runningTask},
			expectedOutcome: outcomeInProgress,
		},
		"scaled to zero": {
			service:         newReplicatedService(0, 0),
			tasks:           nil,
			expectedOutcome: outcomeReady,
		},
		"no status yet": {
			service:         swarm.Service{},
			tasks:           nil,
			expectedOutcome: outcomeInProgress,
		},
		"updating": {
			service: newUpdatedService(1, 1, swarm.UpdateStatus{
				State:     swarm.UpdateStateUpdating,
				StartedAt: &gillUpdate,
			}),
			tasks:           []swarm.Task{runningTask},
			expectedOutcome: outcomeInProgress,
		},
		"rolled back": {
			service: newUpdatedService(1, 1, swarm.UpdateStatus{
				State:     swarm.UpdateStateRollbackCompleted,
				StartedAt: &gillUpdate,
				Message:   "task failed",
			}),
			tasks:                 []swarm.Task{runningTask},
			expectedOutcome:       outcomeRolledBack,
			expectedUpdateMessage: "task failed",
		},
		"rollback from an earlier update": {
			service: newUpdatedService(1, 1, swarm.UpdateStatus{
				State:     swarm.UpdateStateRollbackCompleted,
				StartedAt: &earlierUpdate,
			}),
			tasks:           []swarm.Task{runningTask},
			expectedOutcome: outcomeReady,
		},
		"paused": {
			service: newUpdatedService(1, 1, swarm.UpdateStatus{
				State:     swarm.UpdateStatePaused,
				StartedAt: &gillUpdate,
			}),
			tasks:                 nil,
			expectedOutcome:       outcomePaused,
			expectedUpdateMessage: "paused",
		},
		"paused, an old task still runs": {
			service: newUpdatedService(2, 1, swarm.UpdateStatus{
				State:     swarm.UpdateStatePaused,
				StartedAt: &gillUpdate,
				Message:   "update paused due to failure or early termination of task x",
			}),
			tasks:                 []swarm.Task{runningTask},
			expectedOutcome:       outcomePaused,
			expectedUpdateMessage: "update paused due to failure or early termination of task x",
		},
		"paused by an earlier update": {
			service: newUpdatedService(2, 1, swarm.UpdateStatus{
				State:     swarm.UpdateStatePaused,
				StartedAt: &earlierUpdate,
			}),
			tasks:           []swarm.Task{runningTask},
			expectedOutcome: outcomeInProgress,
		},
		"paused, then restarted": {
			service: newUpdatedService(1, 1, swarm.UpdateStatus{
				State:     swarm.UpdateStatePaused,
				StartedAt: &gillUpdate,
			}),
			tasks:           []swarm.Task{runningTask},
			expectedOutcome: outcomeReady,
		},
		"restarting a failed task": {
			service: newReplicatedService(0, 1),
			tasks: []swarm.Task{
				newFailedTask(1, swarm.TaskStateShutdown),
				{
					Slot:         1,
					Status:       swarm.TaskStatus{State: swarm.TaskStateStarting},
					DesiredState: swarm.TaskStateRunning,
				},
			},
			expectedOutcome: outcomeInProgress,
		},
		"restarting a failed task, not scheduled yet": {
			service: newReplicatedService(0, 1),
			tasks: []swarm.Task{
				{
					Slot:         1,
					NodeID:       "node",
					Status:       swarm.TaskStatus{State: swarm.TaskStateFailed},
					DesiredState: swarm.TaskStateShutdown,
				},
				{
					Slot:         1,
					Status:       swarm.TaskStatus{State: swarm.TaskStateNew},
					DesiredState: swarm.TaskStateReady,
				},
			},
			expectedOutcome: outcomeInProgress,
		},
		"restarting a failed task on another node": {
			service: newReplicatedService(0, 1),
			tasks: []swarm.Task{
				{
					Slot:         1,
					NodeID:       "node",
					Status:       swarm.TaskStatus{State: swarm.TaskStateFailed},
					DesiredState: swarm.TaskStateShutdown,
				},
				{
					Slot:         1,
					NodeID:       "other",
					Status:       swarm.TaskStatus{State: swarm.TaskStateStarting},
					DesiredState: swarm.TaskStateRunning,
				},
			},
			expectedOutcome: outcomeInProgress,
		},
		"restart policy gave up on one node of a global service": {
			service: globalService,
			tasks: []swarm.Task{
				{
					NodeID:       "node",
					Status:       swarm.TaskStatus{State: swarm.TaskStateFailed},
					DesiredState: swarm.TaskStateShutdown,
				},
				{
					NodeID:       "other",
					Status:       swarm.TaskStatus{State: swarm.TaskStateRunning},
					DesiredState: swarm.TaskStateRunning,
				},
			},
			expectedOutcome: outcomeStopped,
		},
		"a global service, one of whose machines was drained after a task had failed there": {
			service: globalServiceOnOneNode,
			tasks: []swarm.Task{
				{
					NodeID:       "drained",
					Status:       swarm.TaskStatus{State: swarm.TaskStateShutdown},
					DesiredState: swarm.TaskStateShutdown,
					Meta:         swarm.Meta{CreatedAt: gillUpdate},
				},
				{
					NodeID:       "drained",
					Status:       swarm.TaskStatus{State: swarm.TaskStateFailed},
					DesiredState: swarm.TaskStateShutdown,
					Meta:         swarm.Meta{CreatedAt: earlierUpdate},
				},
				{
					NodeID:       "other",
					Status:       swarm.TaskStatus{State: swarm.TaskStateRunning},
					DesiredState: swarm.TaskStateRunning,
				},
			},
			expectedOutcome: outcomeReady,
		},
		"a job that is not asked": {
			service:         newReplicatedJob(0),
			tasks:           nil,
			expectedOutcome: outcomeReady,
		},
		"failed task not restarted yet": {
			service:         newReplicatedService(0, 1),
			tasks:           []swarm.Task{newFailedTask(1, swarm.TaskStateRunning)},
			expectedOutcome: outcomeInProgress,
		},
		"restart policy gave up": {
			service: newReplicatedService(0, 1),
			tasks: []swarm.Task{
				newFailedTask(1, swarm.TaskStateShutdown),
				newFailedTask(1, swarm.TaskStateShutdown),
			},
			expectedOutcome: outcomeStopped,
		},
		"restart policy gave up on one slot": {
			service: newReplicatedService(1, 2),
			tasks: []swarm.Task{
				{
					Slot:         1,
					Status:       swarm.TaskStatus{State: swarm.TaskStateRunning},
					DesiredState: swarm.TaskStateRunning,
				},
				newFailedTask(2, swarm.TaskStateShutdown),
			},
			expectedOutcome: outcomeStopped,
		},
		"ended well, and is not started again": {
			service:         newReplicatedService(0, 1),
			tasks:           []swarm.Task{newTask(swarm.TaskStateComplete, swarm.TaskStateShutdown)},
			expectedOutcome: outcomeStopped,
		},
		"replicated job done": {
			service:         newReplicatedJob(2),
			tasks:           []swarm.Task{completeTask, completeTask},
			expectedOutcome: outcomeReady,
		},
		"replicated job running": {
			service:         newReplicatedJob(2),
			tasks:           []swarm.Task{completeTask, runningTask},
			expectedOutcome: outcomeInProgress,
		},
		"global job done": {
			service:         globalJob,
			tasks:           []swarm.Task{completeTask},
			expectedOutcome: outcomeReady,
		},
		"global job that has no task yet": {
			service:         globalJob,
			tasks:           nil,
			expectedOutcome: outcomeInProgress,
		},
	}
	for name, testCase := range testCases {
		t.Run(name, func(t *testing.T) {
			progress := getServiceProgress(testCase.service, testCase.tasks, update)
			assert.Equal(t, testCase.expectedOutcome, progress.outcome)
			assert.Equal(t, testCase.expectedUpdateMessage, progress.updateMessage)
		})
	}
}

// A service goes back to a spec that failed before: Swarm still has the tasks
// that failed then, and they are of the spec that the service has.
func TestGetServiceProgressAfterFailure(t *testing.T) {
	service := newReplicatedService(1, 1)
	earlierTask := newFailedTask(1, swarm.TaskStateShutdown)
	earlierTask.ID = "earlier"
	newerTask := newFailedTask(1, swarm.TaskStateShutdown)
	newerTask.ID = "newer"
	update := serviceUpdate{hasChanged: true}
	updateAfterFailure := serviceUpdate{
		hasChanged:   true,
		endedTaskIDs: map[string]bool{"earlier": true, "running": false},
	}

	testCases := map[string]struct {
		update          serviceUpdate
		tasks           []swarm.Task
		expectedOutcome serviceOutcome
	}{
		"a task that failed since the update": {
			update:          update,
			tasks:           []swarm.Task{earlierTask},
			expectedOutcome: outcomeStopped,
		},
		"a task that had failed before the update": {
			update:          updateAfterFailure,
			tasks:           []swarm.Task{earlierTask},
			expectedOutcome: outcomeInProgress,
		},
		"a task that had failed before the update, and one that failed since": {
			update:          updateAfterFailure,
			tasks:           []swarm.Task{earlierTask, newerTask},
			expectedOutcome: outcomeStopped,
		},
	}
	for name, testCase := range testCases {
		t.Run(name, func(t *testing.T) {
			tasks := testCase.update.listNewTasks(testCase.tasks)
			progress := getServiceProgress(service, tasks, testCase.update)
			assert.Equal(t, testCase.expectedOutcome, progress.outcome)
		})
	}
}

// gill's update is any that Swarm started after the one that it showed before
// gill's change, on the manager's clock: the clock of the installer, here two hours
// ahead, does not count.
func TestIsCurrentUpdate(t *testing.T) {
	previousStart := time.Now().Add(-2 * time.Hour)
	nextStart := previousStart.Add(time.Minute)
	previousStatus := &swarm.UpdateStatus{
		State:     swarm.UpdateStateRollbackCompleted,
		StartedAt: &previousStart,
	}
	nextStatus := &swarm.UpdateStatus{
		State:     swarm.UpdateStateRollbackCompleted,
		StartedAt: &nextStart,
	}

	testCases := map[string]struct {
		update       serviceUpdate
		updateStatus *swarm.UpdateStatus
		expected     bool
	}{
		"the rollback of gill's update": {
			update:       serviceUpdate{hasChanged: true, previousStartedAt: previousStart},
			updateStatus: nextStatus,
			expected:     true,
		},
		"the rollback of the update before": {
			update:       serviceUpdate{hasChanged: true, previousStartedAt: previousStart},
			updateStatus: previousStatus,
			expected:     false,
		},
		"no update yet": {
			update:       serviceUpdate{hasChanged: true, previousStartedAt: previousStart},
			updateStatus: nil,
			expected:     false,
		},
		"a service that had no update before": {
			update:       serviceUpdate{hasChanged: true},
			updateStatus: nextStatus,
			expected:     true,
		},
		"a service that gill left as it was": {
			update:       serviceUpdate{},
			updateStatus: nextStatus,
			expected:     false,
		},
	}
	for name, testCase := range testCases {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, testCase.expected, testCase.update.isCurrentUpdate(testCase.updateStatus))
		})
	}
}

// While Swarm starts a task again, what a person needs is why the last one
// failed; else where the least advanced one is, with what Swarm says of it.
func TestFormatTaskCountAndPhase(t *testing.T) {
	runningTask := newTask(swarm.TaskStateRunning, swarm.TaskStateRunning)
	preparingTask := newTask(swarm.TaskStatePreparing, swarm.TaskStateRunning)
	stoppingTask := newTask(swarm.TaskStateNew, swarm.TaskStateShutdown)
	pendingTask := newTask(swarm.TaskStatePending, swarm.TaskStateRunning)
	pendingTask.Status.Err = "no suitable node"
	olderFailedTask := newFailedTask(1, swarm.TaskStateShutdown)
	olderFailedTask.Status.Err = "task: non-zero exit (2)"
	newerFailedTask := newFailedTask(1, swarm.TaskStateShutdown)
	newerFailedTask.CreatedAt = time.Now()

	testCases := map[string]struct {
		service  swarm.Service
		tasks    []swarm.Task
		expected string
	}{
		"no task": {
			service:  newReplicatedService(0, 1),
			tasks:    nil,
			expected: "0/1 running",
		},
		"the least advanced task": {
			service:  newReplicatedService(1, 3),
			tasks:    []swarm.Task{runningTask, preparingTask, stoppingTask},
			expected: "1/3 running, preparing",
		},
		"what Swarm says of it": {
			service:  newReplicatedService(1, 2),
			tasks:    []swarm.Task{runningTask, pendingTask},
			expected: "1/2 running, pending: no suitable node",
		},
		"the last task that failed": {
			service:  newReplicatedService(0, 1),
			tasks:    []swarm.Task{preparingTask, newerFailedTask, olderFailedTask},
			expected: "0/1 running, restarting: non-zero exit (1)",
		},
		"a job": {
			service:  newReplicatedJob(1),
			tasks:    []swarm.Task{preparingTask},
			expected: "0/1 completed, preparing",
		},
	}
	for name, testCase := range testCases {
		t.Run(name, func(t *testing.T) {
			progress := getServiceProgress(testCase.service, testCase.tasks, serviceUpdate{})
			assert.Equal(t, testCase.expected, progress.formatTaskCountAndPhase())
		})
	}
}
