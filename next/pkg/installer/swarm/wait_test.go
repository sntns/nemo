package swarm

import (
	"context"
	"errors"
	"io"
	"net/netip"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/api/types/swarm"
	"github.com/moby/moby/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/labels"
)

func TestWaitForService(t *testing.T) {
	serviceSpec := swarm.ServiceSpec{
		Annotations: swarm.Annotations{Labels: map[string]string{labels.Service: "web"}},
		Mode:        swarm.ServiceMode{Replicated: &swarm.ReplicatedService{}},
	}
	newService := func(runningTasks uint64) *swarm.Service {
		return &swarm.Service{
			ID:            "web",
			Spec:          serviceSpec,
			ServiceStatus: &swarm.ServiceStatus{RunningTasks: runningTasks, DesiredTasks: 1},
		}
	}
	newRunningTask := func(startedAt time.Time) swarm.Task {
		task := newTask(swarm.TaskStateRunning, swarm.TaskStateRunning)
		task.ID = "running"
		task.Status.Timestamp = startedAt
		return task
	}
	startingTask := newTask(swarm.TaskStateStarting, swarm.TaskStateRunning)
	failedTask := newFailedTask(1, swarm.TaskStateShutdown)
	failedTask.ID = "failed"
	failedTask.Spec.ContainerSpec = &swarm.ContainerSpec{TTY: true}
	failedTask.Status.ContainerStatus = &swarm.ContainerStatus{ExitCode: 1}

	testCases := map[string]struct {
		update serviceUpdate
		// getService and getTasks are given how long the wait lasts.
		getService       func(elapsed time.Duration) *swarm.Service
		getTasks         func(elapsed time.Duration, currentOnly bool) []swarm.Task
		expectedDuration time.Duration
		expectedStatus   event.Status
		expectedText     string
	}{
		"a service that starts, and runs for the monitor": {
			update: serviceUpdate{hasChanged: true},
			getService: func(elapsed time.Duration) *swarm.Service {
				if elapsed < 2*time.Second {
					return newService(0)
				}
				return newService(1)
			},
			getTasks: func(elapsed time.Duration, _ bool) []swarm.Task {
				if elapsed < 2*time.Second {
					return []swarm.Task{startingTask}
				}
				return []swarm.Task{newRunningTask(time.Now())}
			},
			expectedDuration: 7 * time.Second,
			expectedStatus:   event.Done,
			expectedText:     "1/1 running",
		},
		"a service that ends once, and runs again": {
			update: serviceUpdate{hasChanged: true},
			getService: func(elapsed time.Duration) *swarm.Service {
				if elapsed >= 3*time.Second && elapsed < 4*time.Second {
					return newService(0)
				}
				return newService(1)
			},
			getTasks: func(elapsed time.Duration, _ bool) []swarm.Task {
				if elapsed >= 3*time.Second && elapsed < 4*time.Second {
					return []swarm.Task{failedTask, {Slot: 1, Status: startingTask.Status, DesiredState: swarm.TaskStateRunning}}
				}
				return []swarm.Task{newRunningTask(time.Now())}
			},
			expectedDuration: 9 * time.Second,
			expectedStatus:   event.Done,
			expectedText:     "1/1 running",
		},
		"a service that gill left as it was": {
			update:     serviceUpdate{},
			getService: func(time.Duration) *swarm.Service { return newService(1) },
			getTasks: func(time.Duration, bool) []swarm.Task {
				return []swarm.Task{newRunningTask(time.Now().Add(-time.Hour))}
			},
			expectedDuration: 0,
			expectedStatus:   event.Unchanged,
			expectedText:     "",
		},
		"a service whose tasks had failed before the update": {
			update: serviceUpdate{hasChanged: true, endedTaskIDs: map[string]bool{"failed": true}},
			getService: func(time.Duration) *swarm.Service {
				return newService(1)
			},
			getTasks: func(elapsed time.Duration, _ bool) []swarm.Task {
				if elapsed < time.Second {
					return []swarm.Task{failedTask}
				}
				return []swarm.Task{failedTask, newRunningTask(time.Now())}
			},
			expectedDuration: 6 * time.Second,
			expectedStatus:   event.Done,
			expectedText:     "1/1 running",
		},
		"a service that is not started again": {
			update:           serviceUpdate{hasChanged: true},
			getService:       func(time.Duration) *swarm.Service { return newService(0) },
			getTasks:         func(time.Duration, bool) []swarm.Task { return []swarm.Task{failedTask} },
			expectedDuration: 0,
			expectedStatus:   event.Failed,
			expectedText:     "a task ended, and the restart policy does not start it again: non-zero exit (1): no space left",
		},
		"an update that Swarm rolled back": {
			update: serviceUpdate{hasChanged: true},
			getService: func(time.Duration) *swarm.Service {
				startedAt := time.Now()
				service := newService(1)
				service.UpdateStatus = &swarm.UpdateStatus{
					State:     swarm.UpdateStateRollbackCompleted,
					StartedAt: &startedAt,
					Message:   "rollback completed",
				}
				return service
			},
			// The task that failed is not of the spec that is back.
			getTasks: func(_ time.Duration, currentOnly bool) []swarm.Task {
				if currentOnly {
					return []swarm.Task{newRunningTask(time.Now())}
				}
				return []swarm.Task{newRunningTask(time.Now()), failedTask}
			},
			expectedDuration: 0,
			expectedStatus:   event.Failed,
			expectedText:     "Swarm rolled back the update: rollback completed: non-zero exit (1): no space left",
		},
		"a service that someone removed": {
			update:           serviceUpdate{hasChanged: true},
			getService:       func(time.Duration) *swarm.Service { return nil },
			getTasks:         func(time.Duration, bool) []swarm.Task { return nil },
			expectedDuration: 0,
			expectedStatus:   event.Failed,
			expectedText:     "the service was removed while nemo was waiting for it",
		},
		"a service that never starts": {
			update:           serviceUpdate{hasChanged: true},
			getService:       func(time.Duration) *swarm.Service { return newService(0) },
			getTasks:         func(time.Duration, bool) []swarm.Task { return []swarm.Task{startingTask} },
			expectedDuration: time.Minute,
			expectedStatus:   event.Failed,
			expectedText:     "0/1 running, starting: context deadline exceeded",
		},
	}
	for name, testCase := range testCases {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				waitStart := time.Now()
				dockerEngine := &fakeDocker{
					getService: func() *swarm.Service {
						return testCase.getService(time.Since(waitStart))
					},
					getTasks: func(currentOnly bool) []swarm.Task {
						return testCase.getTasks(time.Since(waitStart), currentOnly)
					},
					logs: io.NopCloser(strings.NewReader("starting\r\nno space left\r\n")),
				}
				var events event.Recorder
				deployer := newDeployer(dockerEngine, &events)
				ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
				defer cancel()

				err := deployer.waitForService(ctx, &serviceSpec, "web", testCase.update)

				if testCase.expectedStatus == event.Failed {
					require.EqualError(t, err, "service web: "+testCase.expectedText)
				} else {
					require.NoError(t, err)
				}
				assert.Equal(t, testCase.expectedDuration, time.Since(waitStart))
				emitted := events.Events()
				require.NotEmpty(t, emitted)
				lastEvent := emitted[len(emitted)-1]
				assert.Equal(t, "service:web", lastEvent.Resource)
				assert.Equal(t, testCase.expectedStatus, lastEvent.Status)
				assert.Equal(t, testCase.expectedText, lastEvent.Text)
			})
		})
	}
}

// Swarm gives no error for a task that gets no address: it stays new.
func TestWaitForServiceOnFullNetwork(t *testing.T) {
	testCases := map[string]struct {
		subnets      network.SubnetStatuses
		expectedText string
	}{
		"no address left": {
			subnets:      network.SubnetStatuses{netip.MustParsePrefix("10.0.1.0/24"): {IPsInUse: 256}},
			expectedText: "0/1 running, new: network shop_default has no free address left in 10.0.1.0/24: give it a larger subnet",
		},
		"no address left in one of two subnets": {
			subnets: network.SubnetStatuses{
				netip.MustParsePrefix("10.0.1.0/24"): {IPsInUse: 256},
				netip.MustParsePrefix("10.0.2.0/24"): {IPsInUse: 3, DynamicIPsAvailable: 253},
			},
			expectedText: "0/1 running, new",
		},
		"no IPv4 address left": {
			subnets: network.SubnetStatuses{
				netip.MustParsePrefix("10.0.1.0/24"): {IPsInUse: 256},
				netip.MustParsePrefix("fd00::/64"):   {IPsInUse: 3, DynamicIPsAvailable: 1 << 60},
			},
			expectedText: "0/1 running, new: network shop_default has no free address left in 10.0.1.0/24: give it a larger subnet",
		},
		"a Docker that does not count the addresses": {
			expectedText: "0/1 running, new",
		},
	}
	for name, testCase := range testCases {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				service := newReplicatedService(0, 1)
				service.ID = "web"
				service.Spec.Labels = map[string]string{labels.Service: "web"}
				service.Spec.TaskTemplate.Networks = []swarm.NetworkAttachmentConfig{{Target: "4f2a"}}
				dockerEngine := &fakeDocker{
					getService: func() *swarm.Service { return &service },
					getTasks: func(bool) []swarm.Task {
						return []swarm.Task{newTask(swarm.TaskStateNew, swarm.TaskStateRunning)}
					},
					inspectedNetwork: network.Inspect{Network: network.Network{ID: "4f2a", Name: "shop_default"}},
				}
				if testCase.subnets != nil {
					dockerEngine.inspectedNetwork.Status = &network.Status{IPAM: network.IPAMStatus{Subnets: testCase.subnets}}
				}
				var events event.Recorder
				deployer := newDeployer(dockerEngine, &events)
				ctx, cancel := context.WithTimeoutCause(t.Context(), time.Minute, errors.New("timed out"))
				defer cancel()

				err := deployer.waitForService(ctx, &service.Spec, "web", serviceUpdate{hasChanged: true})

				require.EqualError(t, err, "service web: "+testCase.expectedText+": timed out")
				// The person sees it while nemo waits.
				assert.Equal(t, testCase.expectedText, events.Events()[0].Text)
			})
		})
	}
}

// Why a task ended is the last line of its stderr, else of its stdout.
func TestReadLastLogLine(t *testing.T) {
	newFrame := func(stream stdcopy.StdType, text string) string {
		header := []byte{byte(stream), 0, 0, 0, 0, 0, 0, byte(len(text))}
		return string(header) + text
	}
	testCases := map[string]struct {
		logs     string
		tty      bool
		expected string
	}{
		"stderr": {
			logs:     newFrame(stdcopy.Stderr, "opening\nno space left\n\n") + newFrame(stdcopy.Stdout, "starting\n"),
			expected: "no space left",
		},
		"stdout alone": {
			logs:     newFrame(stdcopy.Stderr, "") + newFrame(stdcopy.Stdout, "starting\r\nno such table\r\n"),
			expected: "no such table",
		},
		"a terminal": {
			logs:     "hello\r\nbye\r\n",
			tty:      true,
			expected: "bye",
		},
		"nothing": {
			logs:     newFrame(stdcopy.Stderr, "") + newFrame(stdcopy.Stdout, ""),
			expected: "",
		},
	}
	for name, testCase := range testCases {
		t.Run(name, func(t *testing.T) {
			dockerEngine := &fakeDocker{logs: io.NopCloser(strings.NewReader(testCase.logs))}
			deployer := newDeployer(dockerEngine, event.Discard)
			task := swarm.Task{
				Spec: swarm.TaskSpec{ContainerSpec: &swarm.ContainerSpec{TTY: testCase.tty}},
			}
			assert.Equal(t, testCase.expected, deployer.readLastLogLine(t.Context(), task))
		})
	}

	t.Run("a machine that keeps no logs", func(t *testing.T) {
		deployer := newDeployer(&fakeDocker{}, event.Discard)
		task := swarm.Task{
			Spec: swarm.TaskSpec{ContainerSpec: &swarm.ContainerSpec{}},
		}
		assert.Empty(t, deployer.readLastLogLine(t.Context(), task))
	})
}

// busySwarm answers once about a service whose task failed. Then it does not answer
// before the context ends.
type busySwarm struct {
	fakeDocker
	listCount int
}

func (d *busySwarm) ServiceList(ctx context.Context, options client.ServiceListOptions) (client.ServiceListResult, error) {
	d.listCount++
	if d.listCount > 1 {
		<-ctx.Done()
		return client.ServiceListResult{}, ctx.Err()
	}
	return d.fakeDocker.ServiceList(ctx, options)
}

// The time may run out while Docker answers. The error still says why the task
// restarts, and not that a request failed.
func TestWaitForServiceTimeoutDuringRequest(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		service := newReplicatedService(0, 1)
		service.ID = "web"
		service.Spec.Labels = map[string]string{labels.Service: "web"}
		failedTask := newFailedTask(1, swarm.TaskStateShutdown)
		failedTask.Spec.ContainerSpec = &swarm.ContainerSpec{TTY: true}
		failedTask.Status.ContainerStatus = &swarm.ContainerStatus{ExitCode: 1}
		startingTask := newTask(swarm.TaskStateStarting, swarm.TaskStateRunning)
		startingTask.Slot = 1
		dockerEngine := &busySwarm{fakeDocker: fakeDocker{
			getService: func() *swarm.Service { return &service },
			getTasks:   func(bool) []swarm.Task { return []swarm.Task{failedTask, startingTask} },
			logs:       io.NopCloser(strings.NewReader("no database\n")),
		}}
		deployer := newDeployer(dockerEngine, event.Discard)
		ctx, cancel := context.WithTimeoutCause(t.Context(), 12*time.Second, errors.New("timed out"))
		defer cancel()

		err := deployer.waitForService(ctx, &service.Spec, "web", serviceUpdate{hasChanged: true})

		require.EqualError(t, err, "service web: 0/1 running: timed out: non-zero exit (1): no database")
	})
}
