//go:build integration

package main_test

import (
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"

	"github.com/sntns/nemo/next/pkg/labels"
	"github.com/sntns/nemo/next/pkg/records"
)

// expectedFailure is what a person reads of an install that fails.
type expectedFailure struct {
	reason string
	status string
}

// What a person reads when an install fails is why: what the container said, or what Docker
// says of it.
func TestInstallFailureReasons(t *testing.T) {
	testCases := []struct {
		name        string
		serviceYAML string
		timeout     string
		// expectedFailures are by orchestrator. One that has none is not tested.
		expectedFailures map[string]expectedFailure
	}{
		{
			name: "a service that ends",
			serviceYAML: `
    image: busybox:1.37
    command: ["sh", "-c", "echo starting; echo could not open /etc/web.conf >&2; exit 3"]
    deploy: {restart_policy: {condition: none}}
`,
			expectedFailures: map[string]expectedFailure{
				"compose": {
					reason: "service web: exited with code 3: could not open /etc/web.conf",
					status: "0/1 running: exited with code 3: could not open /etc/web.conf",
				},
				"swarm": {
					reason: "service web: a task ended, and the restart policy does not start it again: non-zero exit (3): could not open /etc/web.conf",
					status: "0/1 running: non-zero exit (3): could not open /etc/web.conf",
				},
			},
		},
		{
			name: "a service that ends well",
			serviceYAML: `
    image: busybox:1.37
    command: ["true"]
    deploy: {restart_policy: {condition: none}}
`,
			expectedFailures: map[string]expectedFailure{
				"compose": {
					reason: "service web: exited with code 0",
					status: "0/1 running: exited with code 0",
				},
				"swarm": {
					reason: "service web: a task ended, and the restart policy does not start it again",
					status: "0/1 running",
				},
			},
		},
		{
			name: "a job that fails",
			serviceYAML: `
    image: busybox:1.37
    command: ["sh", "-c", "echo no such table; exit 4"]
    deploy: {mode: replicated-job, restart_policy: {condition: none}}
`,
			expectedFailures: map[string]expectedFailure{
				"compose": {
					reason: "job web: exited with code 4: no such table",
					status: "0/1 completed: exited with code 4: no such table",
				},
				"swarm": {
					reason: "job web: a task ended, and the restart policy does not start it again: non-zero exit (4): no such table",
					status: "0/1 completed: non-zero exit (4): no such table",
				},
			},
		},
		{
			name: "a service that ends again and again",
			serviceYAML: `
    image: busybox:1.37
    command: ["sh", "-c", "echo no database; exit 5"]
    deploy: {restart_policy: {condition: any, delay: 1s}}
`,
			timeout: "8s",
			expectedFailures: map[string]expectedFailure{
				"compose": {
					reason: "restarts: no database (timeout 8s, set by parameter nemo-timeout)",
					status: "0/1 running: restarting, exited with code 5: no database",
				},
				"swarm": {
					reason: "service web: 0/1 running: timed out: non-zero exit (5): no database (timeout 8s, set by parameter nemo-timeout)",
					status: "0/1 running, restarting: non-zero exit (5)",
				},
			},
		},
		{
			name: "a service that is not healthy",
			serviceYAML: `
    image: busybox:1.37
    command: ["sleep", "60"]
    stop_grace_period: 0s
    healthcheck: {test: ["CMD-SHELL", "echo no answer; exit 1"], interval: 1s, retries: 1}
    deploy: {restart_policy: {condition: none}}
`,
			expectedFailures: map[string]expectedFailure{
				"compose": {
					reason: "service web: unhealthy: no answer",
					status: "0/1 healthy: unhealthy: no answer",
				},
				"swarm": {
					reason: "service web: a task ended, and the restart policy does not start it again: non-zero exit (137): dockerexec: unhealthy container",
					status: "0/1 running: non-zero exit (137): dockerexec: unhealthy container",
				},
			},
		},
		{
			name: "a program that is not there",
			serviceYAML: `
    image: busybox:1.37
    command: ["serve"]
    deploy: {restart_policy: {condition: none}}
`,
			expectedFailures: map[string]expectedFailure{
				"compose": {
					reason: `exec: "serve": executable file not found in $PATH`,
					status: "0/1 running: the container did not start: failed to create task",
				},
				"swarm": {
					reason: `exec: "serve": executable file not found in $PATH`,
					status: `exec: "serve": executable file not found in $PATH`,
				},
			},
		},
		{
			name: "an image that is not there",
			serviceYAML: `
    image: localhost:1/none:1.0
    command: ["serve"]
    deploy: {restart_policy: {condition: none}}
`,
			timeout: "10s",
			expectedFailures: map[string]expectedFailure{
				"compose": {
					reason: "services.web: pulling image localhost:1/none:1.0",
					status: "missing",
				},
				"swarm": {
					reason: "localhost:1/none:1.0",
					status: "localhost:1/none:1.0",
				},
			},
		},
		{
			name: "a service that no node can run",
			serviceYAML: `
    image: busybox:1.37
    command: ["sleep", "60"]
    stop_grace_period: 0s
    deploy: {placement: {constraints: ["node.labels.disk == ssd"]}}
`,
			timeout: "5s",
			expectedFailures: map[string]expectedFailure{
				"swarm": {
					reason: "service web: 0/1 running, pending: no suitable node (scheduling constraints not satisfied on 1 node): timed out (timeout 5s, set by parameter nemo-timeout)",
					status: "0/1 running, pending: no suitable node (scheduling constraints not satisfied on 1 node)",
				},
			},
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			testOnBothOrchestrators(t, func(t *testing.T, stack *testStack) {
				expected, ok := testCase.expectedFailures[stack.orchestratorName]
				if !ok {
					t.Skipf("it does not happen on %s", stack.orchestratorName)
				}
				stack.createDefaultNetwork()
				web := stack.newInstallation("web", "services:\n  web:"+testCase.serviceYAML)
				if testCase.timeout != "" {
					web.parameters["nemo-timeout"] = testCase.timeout
				}

				web.checkFailure("install", expected.reason)

				// A service that keeps ending runs for a moment each time.
				foundStatus := web.readStatus()
				deadline := time.Now().Add(10 * time.Second)
				for !strings.Contains(foundStatus, expected.status) && time.Now().Before(deadline) {
					time.Sleep(200 * time.Millisecond)
					foundStatus = web.readStatus()
				}
				if !strings.Contains(foundStatus, expected.status) {
					t.Errorf("expected a status with %q, got %q", expected.status, foundStatus)
				}
				web.mustRun("uninstall")
			})
		})
	}
}

// Nothing is touched if what the project needs is not there.
func TestInstallWithoutStackNetwork(t *testing.T) {
	testOnBothOrchestrators(t, func(t *testing.T, stack *testStack) {
		web := stack.newInstallation("web", sleepYAML)
		web.parameters["SECONDS"] = "3600"

		web.checkFailure("install", "networks.default: network "+stack.getDefaultNetworkName()+" does not exist")

		stack.checkNoServiceLeft()
	})
}

// Swarm lets a task wait for an address for ever, without an error.
func TestInstallOnFullNetwork(t *testing.T) {
	t.Parallel()
	stack := newStack(t, "swarm")
	_, err := stack.dockerClient.NetworkCreate(t.Context(), stack.getDefaultNetworkName(), client.NetworkCreateOptions{
		Driver: "overlay",
		Labels: map[string]string{labels.Stack: stack.name},
		IPAM:   &network.IPAM{Config: []network.IPAMConfig{{Subnet: netip.MustParsePrefix("10.77.0.0/29")}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	web := stack.newInstallation("web", `
services:
  web:
    image: busybox:1.37
    command: ["sleep", "3600"]
    stop_grace_period: 0s
    deploy: {replicas: 8, endpoint_mode: dnsrr}
`)
	web.parameters["nemo-timeout"] = "15s"

	web.checkFailure("install", "network "+stack.getDefaultNetworkName()+" has no free address left in 10.77.0.0/29: give it a larger subnet")
}

// Once what was wrong is repaired, the next install goes on.
func TestInstallAfterFailedInstall(t *testing.T) {
	testOnBothOrchestrators(t, func(t *testing.T, stack *testStack) {
		stack.createDefaultNetwork()
		web := stack.newInstallation("web", `
services:
  web:
    image: busybox:1.37
    command: ["sh", "-c", "test -e /data/ready || exit 1; exec sleep 3600"]
    volumes: ["data:/data"]
    stop_grace_period: 0s
    deploy: {restart_policy: {condition: none}}
volumes: {data: }
`)
		if result := web.run("install"); result.Status != records.Failed {
			t.Fatalf("expected the install to fail, got %+v", result)
		}

		stack.runShellInVolume(stack.name+"_data", "touch /v/ready")
		web.mustRun("install")

		web.checkStatus("Ready")
	})
}

// A service that ends again and again runs for a moment when it is looked at: a second
// install does not take that for a success.
func TestInstallServiceThatKeepsEnding(t *testing.T) {
	testOnBothOrchestrators(t, func(t *testing.T, stack *testStack) {
		stack.createDefaultNetwork()
		web := stack.newInstallation("web", `
services:
  web:
    image: busybox:1.37
    command: ["sh", "-c", "sleep 3; echo no database; exit 5"]
    deploy: {restart_policy: {condition: any, delay: 100ms}}
`)
		web.parameters["nemo-timeout"] = "12s"

		web.checkFailure("install", "no database")
		web.checkFailure("install", "no database")
	})
}

// An update that its author asked Swarm to roll back fails, with what the new container said,
// and leaves the old one.
func TestUpgradeRolledBackBySwarm(t *testing.T) {
	t.Parallel()
	stack := newStack(t, "swarm")
	stack.createDefaultNetwork()
	web := stack.newInstallation("web", `
services:
  web:
    image: busybox:1.37
    command: ["sh", "-c", "test $COLOR = blue || { echo $COLOR is no color; exit 6; }; exec sleep 3600"]
    environment: {COLOR: "${COLOR}"}
    stop_grace_period: 0s
    deploy:
      restart_policy: {condition: none}
      update_config: {failure_action: rollback, monitor: 2s}
      rollback_config: {monitor: 1s}
`)
	web.parameters["COLOR"] = "blue"
	web.mustRun("install")

	web.parameters["COLOR"] = "teapot"
	result := web.run("upgrade")
	if result.Status != records.Failed {
		t.Errorf("expected the upgrade to fail, got %+v", result)
	}
	if !strings.Contains(result.Reason, "Swarm rolled back the update") {
		t.Errorf("expected the reason to say what Swarm did, got %q", result.Reason)
	}
	if !strings.HasSuffix(result.Reason, "non-zero exit (6): teapot is no color") {
		t.Errorf("expected the reason to end with what the container said, got %q", result.Reason)
	}

	web.parameters["COLOR"] = "blue"
	web.mustRun("upgrade")
	web.checkStatus("Ready")
}

// Docker refuses the new container: the old one goes on, with its data.
func TestUpgradeRefusedByDocker(t *testing.T) {
	const colorsYAML = `
services:
  web:
    image: busybox:1.37
    command: ["sh", "-c", "echo $COLOR >> /data/colors; exec sleep 3600"]
    environment: {COLOR: "${COLOR}"}
    volumes: ["/data"]
    stop_grace_period: 0s
`
	t.Parallel()
	stack := newStack(t, "compose")
	stack.createDefaultNetwork()
	web := stack.newInstallation("web", colorsYAML)
	web.parameters["COLOR"] = "blue"
	web.mustRun("install")
	formerContainerID := stack.getRunningContainer("web").ID

	web.composeYAML = colorsYAML + "    mem_limit: 1k\n"
	web.checkFailure("upgrade", "memory limit")
	if containerID := stack.getRunningContainer("web").ID; containerID != formerContainerID {
		t.Errorf("expected the container %s to go on, got %s", formerContainerID, containerID)
	}

	web.composeYAML = colorsYAML
	web.parameters["COLOR"] = "green"
	web.mustRun("upgrade")
	newContainer := stack.getRunningContainer("web")
	if colors := stack.runShellInVolume(newContainer.Mounts[0].Name, "cat /v/colors"); colors != "blue\ngreen\n" {
		t.Errorf("expected the new container to have the former data, got %q", colors)
	}
	if expectedName := "/" + stack.name + "-web-1"; newContainer.Name != expectedName {
		t.Errorf("expected the new container to be named %s, got %s", expectedName, newContainer.Name)
	}
}
