package compose

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
	"golang.org/x/sync/errgroup"

	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/installer/compose/convert"
)

const (
	// monitorDuration is the time that a new container without a health check
	// must stay up before its service is ready. Like the monitor of Swarm, it
	// lets gill notice a container that starts and then exits.
	monitorDuration = 5 * time.Second
	pollInterval    = 500 * time.Millisecond
	// logsTimeout limits the reading of the logs of a failed container, because
	// Docker may not answer.
	logsTimeout = 5 * time.Second
)

// waitForService waits until the containers of a service are ready, and emits the
// progress and the end of its step.
func (d *Deployer) waitForService(ctx context.Context, serviceSpec *convert.ServiceSpec, serviceContainers []serviceContainer, hasChanged bool) error {
	resource := formatServiceResource(serviceSpec.Name, serviceSpec.IsJob)
	containerCount := int64(len(serviceContainers))
	hasStartedContainer := slices.ContainsFunc(serviceContainers, func(serviceContainer serviceContainer) bool {
		return serviceContainer.hasChanged
	})
	if hasStartedContainer {
		d.events.Emit(event.Event{
			Kind:     event.Step,
			Resource: resource,
			Status:   event.Working,
			Text:     fmt.Sprintf("0/%d %s", containerCount, serviceSpec.Condition),
			Current:  0,
			Total:    containerCount,
		})
	}

	var readyCount atomic.Int64
	waitGroup, waitCtx := errgroup.WithContext(ctx)
	for _, serviceContainer := range serviceContainers {
		waitGroup.Go(func() error {
			// Docker restarts a container that exits: say why, instead of a service that
			// only seems slow.
			emitRestart := func(restart error) {
				d.events.Emit(event.Event{
					Kind:     event.Step,
					Resource: resource,
					Status:   event.Working,
					Text:     fmt.Sprintf("%d/%d %s, %s", readyCount.Load(), containerCount, serviceSpec.Condition, restart),
					Current:  readyCount.Load(),
					Total:    containerCount,
				})
			}
			if err := d.waitForContainer(waitCtx, serviceContainer, serviceSpec.Condition, emitRestart); err != nil {
				return err
			}
			currentCount := readyCount.Add(1)
			// The event of the end of the step counts the last container.
			if serviceContainer.hasChanged && currentCount < containerCount {
				d.events.Emit(event.Event{
					Kind:     event.Step,
					Resource: resource,
					Status:   event.Working,
					Text:     fmt.Sprintf("%d/%d %s", currentCount, containerCount, serviceSpec.Condition),
					Current:  currentCount,
					Total:    containerCount,
				})
			}
			return nil
		})
	}
	if err := waitGroup.Wait(); err != nil {
		d.events.Emit(event.Event{
			Kind:     event.Step,
			Resource: resource,
			Status:   event.StatusFromError(err),
			Text:     err.Error(),
			Total:    containerCount,
		})
		return fmt.Errorf("%s: %w", formatServiceName(serviceSpec.Name, serviceSpec.IsJob), err)
	}

	if !hasChanged {
		d.events.Emit(event.Event{
			Kind:     event.Step,
			Resource: resource,
			Status:   event.Unchanged,
			Current:  containerCount,
			Total:    containerCount,
		})
		return nil
	}
	d.events.Emit(event.Event{
		Kind:     event.Step,
		Resource: resource,
		Status:   event.Done,
		Text:     fmt.Sprintf("%d/%d %s", containerCount, containerCount, serviceSpec.Condition),
		Current:  containerCount,
		Total:    containerCount,
	})
	return nil
}

// waitForContainer waits until a container reaches a condition. A container
// without a health check must also run for monitorDuration without a restart.
// Otherwise, one that Docker restarts again and again would seem to run each
// time gill looks at it. Each time that Docker restarts the container, it calls onRestart
// with the reason.
func (d *Deployer) waitForContainer(ctx context.Context, serviceContainer serviceContainer, condition convert.Condition, onRestart func(restart error)) error {
	// monitoredStart is the start of the container, and readySince is when gill
	// first saw it ready since then. Both change if Docker restarts the container.
	monitoredStart := ""
	var readySince time.Time
	// inspectedContainer has the last answer of Docker. It has no state before the
	// first one.
	var inspectedContainer container.InspectResponse
	for {
		currentContainer, err := d.dockerClient.ContainerInspect(ctx, serviceContainer.id)
		if ctx.Err() != nil && inspectedContainer.State != nil {
			// The time ran out during this request.
			return d.explainWaitEnd(ctx, condition, inspectedContainer)
		}
		if err != nil {
			return err
		}
		hasRestarted := inspectedContainer.State != nil && currentContainer.RestartCount > inspectedContainer.RestartCount
		inspectedContainer = currentContainer
		if hasRestarted {
			restart := errors.New("after " + formatRestartCount(inspectedContainer.RestartCount))
			onRestart(d.explainContainerFailure(ctx, restart, inspectedContainer))
		}
		state := inspectedContainer.State
		isReached, err := isConditionReached(state, condition)
		if err != nil {
			return d.explainContainerFailure(ctx, err, inspectedContainer)
		}

		if isReached {
			if condition == convert.Completed {
				return nil
			}
			if state.Health != nil && state.Health.Status == container.Healthy {
				return nil
			}
			// gill did not start this container, so it may have run for longer
			// than monitorDuration already. The clocks of the two machines may
			// differ: at worst, gill waits when it did not have to, or does not
			// wait.
			startedAt, err := time.Parse(time.RFC3339Nano, state.StartedAt)
			if err == nil && !serviceContainer.hasChanged && time.Since(startedAt) >= monitorDuration {
				return nil
			}
		}
		if !isReached || state.StartedAt != monitoredStart {
			monitoredStart = state.StartedAt
			readySince = time.Now()
		} else if time.Since(readySince) >= monitorDuration {
			return nil
		}

		select {
		case <-ctx.Done():
			return d.explainWaitEnd(ctx, condition, inspectedContainer)
		case <-time.After(pollInterval):
		}
	}
}

// explainWaitEnd returns why a container did not reach a condition before the context
// ended.
func (d *Deployer) explainWaitEnd(ctx context.Context, condition convert.Condition, inspectedContainer container.InspectResponse) error {
	if errors.Is(ctx.Err(), context.Canceled) {
		return ctx.Err() // gill was stopped, or another service failed
	}
	if condition == convert.Running && inspectedContainer.State.Running && inspectedContainer.State.Health != nil {
		condition = convert.Healthy // the container runs: it is its healthcheck that has not succeeded
	}
	err := fmt.Errorf("not %s: %w", condition, context.Cause(ctx))
	if inspectedContainer.RestartCount > 0 {
		err = fmt.Errorf("%w, after %s", err, formatRestartCount(inspectedContainer.RestartCount))
	}
	return d.explainContainerFailure(ctx, err, inspectedContainer)
}

func formatRestartCount(restartCount int) string {
	if restartCount == 1 {
		return "1 restart"
	}
	return fmt.Sprintf("%d restarts", restartCount)
}

// isConditionReached reports whether a container has reached a condition. It
// returns an error if the container cannot reach it any more. As with docker compose
// up --wait, a container that has a healthcheck is running only once it is healthy.
func isConditionReached(state *container.State, condition convert.Condition) (bool, error) {
	if state.Paused {
		return false, errors.New("the container is paused")
	}
	if state.Restarting {
		return false, nil
	}
	if state.Running {
		if condition == convert.Completed {
			return false, nil
		}
		if state.Health == nil {
			return true, nil
		}
		switch state.Health.Status {
		case container.Healthy, container.NoHealthcheck:
			return true, nil
		case container.Unhealthy:
			checkOutput := ""
			if len(state.Health.Log) > 0 {
				lastCheck := state.Health.Log[len(state.Health.Log)-1]
				checkOutput = strings.TrimSpace(lastCheck.Output)
			}
			if checkOutput == "" {
				return false, errors.New("unhealthy")
			}
			return false, errors.New("unhealthy: " + checkOutput)
		}
		return false, nil
	}

	switch state.Status {
	case container.StateCreated:
		return false, errors.New("the container did not start")
	case container.StateExited:
		if state.ExitCode == 0 && condition == convert.Completed {
			return true, nil
		}
		return false, fmt.Errorf("exited with code %d", state.ExitCode)
	case container.StateDead:
		return false, fmt.Errorf("exited with code %d", state.ExitCode)
	}
	return false, nil
}

// explainContainerFailure adds to an error the reason why the container ended:
// the error that Docker gives, or the last line that the container printed.
func (d *Deployer) explainContainerFailure(ctx context.Context, err error, inspectedContainer container.InspectResponse) error {
	if inspectedContainer.State.Running && inspectedContainer.RestartCount == 0 {
		return err
	}
	reason := inspectedContainer.State.Error
	if inspectedContainer.State.OOMKilled {
		reason = "out of memory"
	}
	if reason == "" {
		reason = d.readLastLogLine(ctx, inspectedContainer)
	}
	if reason == "" {
		return err
	}
	return fmt.Errorf("%w: %s", err, reason)
}

// readLastLogLine returns the last line that a container printed, in stderr if
// there is one, or else in stdout. It is empty if the logs cannot be read, for
// example because Docker keeps no logs.
func (d *Deployer) readLastLogLine(ctx context.Context, inspectedContainer container.InspectResponse) string {
	// The context of the action may have ended, if the action lasted too long.
	logsCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), logsTimeout)
	defer cancel()
	logs, err := d.dockerClient.API().ContainerLogs(logsCtx, inspectedContainer.ID, client.ContainerLogsOptions{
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
	if inspectedContainer.Config.Tty {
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
