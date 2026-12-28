package swarm

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/api/types/swarm"
	"github.com/moby/moby/client"

	"github.com/sntns/nemo/next/pkg/event"
)

const (
	pollInterval = 500 * time.Millisecond
	// defaultMonitorDuration is the default of Swarm for the monitor of an update.
	defaultMonitorDuration = 5 * time.Second
	// logsTimeout limits the reading of the logs of a failed task, because its
	// node may not answer.
	logsTimeout = 5 * time.Second
)

// waitForService waits until a service runs, or until a job has succeeded. Like
// docker service update, it then waits for the monitor time of the service, to
// notice a task that starts and then exits, or that Swarm restarts again and
// again. It emits an event when the number of running tasks changes, and one at
// the end of the step.
func (d *Deployer) waitForService(ctx context.Context, serviceSpec *swarm.ServiceSpec, serviceID string, update serviceUpdate) error {
	step := event.Event{
		Kind:     event.Step,
		Resource: formatServiceResource(serviceSpec),
		Status:   event.Working,
	}
	var readySince time.Time
	// tasks and progress have the last answer of Swarm. progress has no outcome
	// before the first one.
	var tasks []swarm.Task
	var progress serviceProgress
	for {
		services, err := d.listServices(ctx, client.Filters{}.Add("id", serviceID))
		if ctx.Err() != nil && progress.outcome != "" {
			// The time ran out during this request.
			return d.failServiceStep(step, serviceSpec, d.explainWaitEnd(ctx, tasks, progress))
		}
		if err != nil {
			return d.failServiceStep(step, serviceSpec, err)
		}
		if len(services) == 0 {
			return d.failServiceStep(step, serviceSpec, errors.New("the service was removed while nemo was waiting for it"))
		}
		currentTasks, err := d.listCurrentTasks(ctx, serviceID)
		if ctx.Err() != nil && progress.outcome != "" {
			return d.failServiceStep(step, serviceSpec, d.explainWaitEnd(ctx, tasks, progress))
		}
		if err != nil {
			return d.failServiceStep(step, serviceSpec, err)
		}
		existingService := services[0]
		tasks = update.listNewTasks(currentTasks)
		progress = getServiceProgress(existingService, tasks, update)
		if progress.phase == string(swarm.TaskStateNew) {
			// Swarm gives no error for a task that gets no address.
			fullNetwork := d.findFullNetwork(ctx, existingService)
			if fullNetwork != "" {
				progress.phase += ": " + fullNetwork
			}
		}

		switch progress.outcome {
		case outcomeRolledBack:
			// The current tasks are those of the former spec, which is back.
			// The failed tasks of the update are only in the list of all the
			// tasks.
			allTasks, err := d.listTasks(ctx, serviceID)
			if err != nil {
				return d.failServiceStep(step, serviceSpec, err)
			}
			err = d.explainTaskFailure(ctx, update.listNewTasks(allTasks), "Swarm rolled back the update: "+progress.updateMessage)
			return d.failServiceStep(step, serviceSpec, err)

		case outcomeStopped:
			err := d.explainTaskFailure(ctx, tasks, "a task ended, and the restart policy does not start it again")
			return d.failServiceStep(step, serviceSpec, err)

		case outcomePaused:
			err := d.explainTaskFailure(ctx, tasks, "a task failed, and Swarm paused the update as update_config.failure_action asks: "+progress.updateMessage)
			return d.failServiceStep(step, serviceSpec, err)

		case outcomeReady:
			if readySince.IsZero() {
				readySince = time.Now()
			}
			monitorDuration := defaultMonitorDuration
			if existingService.Spec.UpdateConfig != nil && existingService.Spec.UpdateConfig.Monitor != 0 {
				monitorDuration = existingService.Spec.UpdateConfig.Monitor
			}
			if isJob(&existingService.Spec) {
				monitorDuration = 0
			}
			hasStayedReady := time.Since(readySince) >= monitorDuration
			if !update.hasChanged {
				// The service did not change, so its tasks may have run
				// for longer than the monitor time already. The clocks of the
				// two machines may differ: at worst, gill waits when it did not
				// have to, or does not wait.
				var lastTaskStart time.Time
				for _, task := range tasks {
					if isTaskRunning(task) && task.Status.Timestamp.After(lastTaskStart) {
						lastTaskStart = task.Status.Timestamp
					}
				}
				hasStayedReady = hasStayedReady || time.Since(lastTaskStart) >= monitorDuration
			}
			if hasStayedReady {
				step.Status = event.Unchanged
				step.Text = ""
				if update.hasChanged {
					step.Status = event.Done
					step.Text = progress.formatTaskCount()
				}
				step.Current = progress.readyTasks
				step.Total = progress.desiredTasks
				d.events.Emit(step)
				return nil
			}

		case outcomeInProgress:
			readySince = time.Time{}
			progressText := progress.formatTaskCountAndPhase()
			if progressText != step.Text {
				step.Text = progressText
				step.Current = progress.readyTasks
				step.Total = progress.desiredTasks
				d.events.Emit(step)
			}
		}

		select {
		case <-ctx.Done():
			return d.failServiceStep(step, serviceSpec, d.explainWaitEnd(ctx, tasks, progress))
		case <-time.After(pollInterval):
		}
	}
}

// findFullNetwork tells which network of a service has no free address left. It returns an
// empty text if there is none, or if the Docker Engine does not count the addresses: those
// before Docker 29 do not.
func (d *Deployer) findFullNetwork(ctx context.Context, existingService swarm.Service) string {
	for _, attachment := range existingService.Spec.TaskTemplate.Networks {
		inspectResult, err := d.dockerClient.API().NetworkInspect(ctx, attachment.Target, client.NetworkInspectOptions{Scope: "swarm"})
		if err != nil || inspectResult.Network.Status == nil {
			continue
		}
		subnets := inspectResult.Network.Status.IPAM.Subnets
		for _, isIPv4 := range []bool{true, false} {
			var fullSubnets []string
			hasFreeAddress := false
			for subnet, subnetStatus := range subnets {
				if subnet.Addr().Is4() != isIPv4 {
					continue
				}
				if subnetStatus.DynamicIPsAvailable > 0 {
					hasFreeAddress = true
				}
				fullSubnets = append(fullSubnets, subnet.String())
			}
			if len(fullSubnets) > 0 && !hasFreeAddress {
				slices.Sort(fullSubnets)
				return fmt.Sprintf("network %s has no free address left in %s: give it a larger subnet", inspectResult.Network.Name, strings.Join(fullSubnets, ", "))
			}
		}
	}
	return ""
}

// explainWaitEnd returns why a service was not ready before the context ended.
func (d *Deployer) explainWaitEnd(ctx context.Context, tasks []swarm.Task, progress serviceProgress) error {
	if errors.Is(ctx.Err(), context.Canceled) {
		return ctx.Err() // gill was stopped, or another service failed
	}
	// explainTaskFailure adds the reason of a failure, which the phase already has:
	// use the count of the tasks only.
	progressText := progress.formatTaskCountAndPhase()
	if findLastFailedTask(tasks) != nil {
		progressText = progress.formatTaskCount()
	}
	return d.explainTaskFailure(ctx, tasks, fmt.Sprintf("%s: %v", progressText, context.Cause(ctx)))
}

// failServiceStep emits the failure of the step of a service, and returns its
// error.
func (d *Deployer) failServiceStep(step event.Event, serviceSpec *swarm.ServiceSpec, err error) error {
	step.Status = event.StatusFromError(err)
	step.Text = err.Error()
	d.events.Emit(step)
	return fmt.Errorf("%s: %w", formatServiceName(serviceSpec), err)
}

// explainTaskFailure adds to a message the reason of the last failed task: the
// error that Swarm gives, and the last line of the logs if the container
// exited.
func (d *Deployer) explainTaskFailure(ctx context.Context, tasks []swarm.Task, message string) error {
	failedTask := findLastFailedTask(tasks)
	if failedTask == nil {
		return errors.New(message)
	}
	message += ": " + formatTaskError(*failedTask)
	containerStatus := failedTask.Status.ContainerStatus
	if containerStatus != nil && containerStatus.ExitCode != 0 {
		lastLine := d.readLastLogLine(ctx, *failedTask)
		if lastLine != "" {
			message += ": " + lastLine
		}
	}
	return errors.New(message)
}

// readLastLogLine returns the last line that a task printed, in stderr if there
// is one, or else in stdout. It is empty if the logs cannot be read, for
// example because the Docker Engine of the node keeps no logs.
func (d *Deployer) readLastLogLine(ctx context.Context, task swarm.Task) string {
	// The context of the action may have ended, if the action lasted too long.
	logsCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), logsTimeout)
	defer cancel()
	logs, err := d.dockerClient.API().TaskLogs(logsCtx, task.ID, client.TaskLogsOptions{
		ShowStdout: true,
		ShowStderr: true,
		Tail:       "20",
	})
	if err != nil {
		return ""
	}
	defer logs.Close()

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	if task.Spec.ContainerSpec.TTY {
		_, err = io.Copy(&stdout, logs)
	} else {
		_, err = stdcopy.StdCopy(&stdout, &stderr, logs)
	}
	if err != nil {
		return ""
	}
	for _, output := range []string{stderr.String(), stdout.String()} {
		lines := strings.Split(strings.TrimSpace(output), "\n")
		lastLine := strings.TrimSpace(lines[len(lines)-1])
		if lastLine != "" {
			return lastLine
		}
	}
	return ""
}
