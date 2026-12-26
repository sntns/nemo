//go:build integration

package compose_test

import (
	"fmt"
	"io"
	"maps"
	"testing"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"

	"github.com/sntns/nemo/next/pkg/orchestrator"
	"github.com/sntns/nemo/next/pkg/target"
)

// newServiceOptions describes the container of a service of the installation api, on no
// network of the stack.
func newServiceOptions(serviceName, command string) client.ContainerCreateOptions {
	options := newContainerOptions("", target.Attachment{Stack: "shop", Installation: "api", Service: serviceName})
	options.Config.Cmd = []string{"sh", "-c", command}
	return options
}

// A container that ended well is a job's; one that a person stopped, or that failed,
// is down.
func TestListServices(t *testing.T) {
	env := newDockerEnv(t)
	shop := env.openStack("shop")

	env.runContainerToEnd(newServiceOptions("done", "true"))
	env.runContainerToEnd(newServiceOptions("failed", "exit 3"))
	env.createContainer(newServiceOptions("never-started", "true"))

	stoppedOptions := newServiceOptions("stopped", "trap 'exit 0' TERM; while :; do sleep 0.1; done")
	stoppedOptions.HostConfig.RestartPolicy = container.RestartPolicy{Name: container.RestartPolicyUnlessStopped}
	stoppedID := env.runContainer(stoppedOptions)
	if _, err := env.dockerClient.ContainerStop(t.Context(), stoppedID, client.ContainerStopOptions{}); err != nil {
		t.Fatal(err)
	}

	healthyOptions := newServiceOptions("healthy", "exec sleep 100000")
	healthyOptions.Config.Healthcheck = &container.HealthConfig{
		Test:     []string{"CMD-SHELL", "true"},
		Interval: 100 * time.Millisecond,
		Retries:  1,
	}
	env.runContainer(healthyOptions)
	unhealthyOptions := newServiceOptions("unhealthy", "exec sleep 100000")
	unhealthyOptions.Config.Healthcheck = &container.HealthConfig{
		Test:     []string{"CMD-SHELL", "false"},
		Interval: 100 * time.Millisecond,
		Retries:  1,
	}
	env.runContainer(unhealthyOptions)

	env.runContainer(newServiceOptions("two", "exec sleep 100000"))
	secondOptions := newServiceOptions("two", "exec sleep 100000")
	secondOptions.Name = "shop-two-2"
	env.killContainer(env.runContainer(secondOptions))

	expectedServices := map[string]string{
		"done":          "exited 1/1",
		"failed":        "exited 0/1",
		"never-started": "created 0/1",
		"stopped":       "exited 0/1",
		"healthy":       "healthy 1/1",
		"unhealthy":     "unhealthy 0/1",
		"two":           "exited 1/2",
	}
	var foundServices map[string]string
	deadline := time.Now().Add(5 * time.Second) // a health check takes a moment
	for time.Now().Before(deadline) {
		services, err := shop.ListServices(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		foundServices = map[string]string{}
		for _, service := range services {
			foundServices[service.Name] = fmt.Sprintf("%s %d/%d", service.State, service.Running, service.Desired)
		}
		if maps.Equal(foundServices, expectedServices) {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Errorf("expected the services %v, got %v", expectedServices, foundServices)
}

func TestGetServiceLogsOfTwoContainers(t *testing.T) {
	env := newDockerEnv(t)
	web := target.Attachment{Stack: "shop", Installation: "web", Service: "web"}
	firstOptions := newContainerOptions("", web)
	firstOptions.Config.Cmd = formatPrintCommand("first\n", true)
	env.runContainerToEnd(firstOptions)
	terminalOptions := newContainerOptions("", web)
	terminalOptions.Name = "shop-web-2"
	terminalOptions.Config.Cmd = formatPrintCommand("with a terminal\n", true)
	terminalOptions.Config.Tty = true
	env.runContainerToEnd(terminalOptions)

	logs, err := env.openStack("shop").GetServiceLogs(t.Context(), "web", orchestrator.LogOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer logs.Close()
	lines, err := io.ReadAll(logs)
	if err != nil {
		t.Fatal(err)
	}
	if string(lines) != "first\nwith a terminal\r\n" {
		t.Errorf("expected the lines of both containers, got %q", lines)
	}
}
