//go:build integration

package main_test

import (
	"strings"
	"testing"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
)

func TestUpgradeWithoutChange(t *testing.T) {
	testOnBothOrchestrators(t, func(t *testing.T, stack *testStack) {
		web := stack.newShopInstallation()
		web.mustRun("install")
		databaseID := stack.getRunningContainer("db").ID
		siteID := stack.getRunningContainer("web").ID
		jobID := stack.getLastContainerID("migrate")

		web.mustRun("upgrade")

		if containerID := stack.getRunningContainer("db").ID; containerID != databaseID {
			t.Errorf("expected the container %s of db to go on, got %s", databaseID, containerID)
		}
		if containerID := stack.getRunningContainer("web").ID; containerID != siteID {
			t.Errorf("expected the container %s of web to go on, got %s", siteID, containerID)
		}
		if stack.getLastContainerID("migrate") == jobID {
			t.Error("expected the job to run again")
		}
	})
}

func TestUpgradeChangedService(t *testing.T) {
	testOnBothOrchestrators(t, func(t *testing.T, stack *testStack) {
		web := stack.newShopInstallation()
		web.mustRun("install")
		databaseID := stack.getRunningContainer("db").ID
		siteID := stack.getRunningContainer("web").ID

		web.parameters["GREETING"] = "two"
		web.mustRun("upgrade")

		if stack.getRunningContainer("db").ID == databaseID {
			t.Error("expected the service that changed to have a new container")
		}
		if containerID := stack.getRunningContainer("web").ID; containerID != siteID {
			t.Errorf("expected the container %s of web to go on, got %s", siteID, containerID)
		}
		if databaseLogs := stack.readServiceLogs("db"); !strings.Contains(databaseLogs, "hello two") {
			t.Errorf("expected the database to read its new config, got %q", databaseLogs)
		}
		// Compose has no config: gill copies the content in the container.
		if configs := stack.listConfigs(); stack.orchestratorName == "swarm" && len(configs) != 1 {
			t.Errorf("expected the former config to go, got %v", configs)
		}
	})
}

func TestUpgradeWithForceRecreate(t *testing.T) {
	testOnBothOrchestrators(t, func(t *testing.T, stack *testStack) {
		web := stack.newSleepInstallation()
		web.mustRun("install")
		formerContainerID := stack.getRunningContainer("web").ID

		web.forceRecreate = true
		if !web.mustRun("upgrade") {
			t.Error("expected the upgrade to say that it changed something")
		}
		if stack.getLastContainerID("web") == formerContainerID {
			t.Error("expected the service to have a new container")
		}
	})
}

func TestUpgradeStoppedService(t *testing.T) {
	testOnBothOrchestrators(t, func(t *testing.T, stack *testStack) {
		web := stack.newSleepInstallation()
		web.mustRun("install")

		if stack.orchestratorName == "swarm" {
			service := stack.getSwarmService("web")
			service.Spec.Mode.Replicated.Replicas = new(uint64(0))
			stack.updateSwarmService(service)
			web.checkStatus("Failed\nweb Failed: replicas changed outside nemo")
		} else {
			containerID := stack.getRunningContainer("web").ID
			_, err := stack.dockerClient.ContainerKill(t.Context(), containerID, client.ContainerKillOptions{Signal: "KILL"})
			if err != nil {
				t.Fatal(err)
			}
			web.checkStatus("Failed\nweb Failed: 0/1 running: exited with code 137")
		}

		if !web.mustRun("upgrade") {
			t.Error("expected the upgrade to say that it changed something")
		}
		web.checkStatus("Ready")
	})
}

func TestUpgradeRemovedService(t *testing.T) {
	testOnBothOrchestrators(t, func(t *testing.T, stack *testStack) {
		web := stack.newSleepInstallation()
		web.mustRun("install")
		stack.removeService("web")

		if !web.mustRun("upgrade") {
			t.Error("expected the upgrade to say that it changed something")
		}
		web.checkStatus("Ready")
	})
}

func TestUpgradePausedContainer(t *testing.T) {
	t.Parallel()
	stack := newStack(t, "compose")
	web := stack.newSleepInstallation()
	web.mustRun("install")
	containerID := stack.getRunningContainer("web").ID
	if _, err := stack.dockerClient.ContainerPause(t.Context(), containerID, client.ContainerPauseOptions{}); err != nil {
		t.Fatal(err)
	}
	web.checkStatus("Failed\nweb Failed: 0/1 running: the container is paused")

	web.mustRun("upgrade")

	web.checkStatus("Ready")
}

// nemo made the network of a service again, and was killed before it put the service back.
func TestUpgradeServiceOffItsNetwork(t *testing.T) {
	testOnBothOrchestrators(t, func(t *testing.T, stack *testStack) {
		web := stack.newSleepInstallation()
		web.mustRun("install")

		networkName := stack.getDefaultNetworkName()
		if stack.orchestratorName == "swarm" {
			service := stack.getSwarmService("web")
			service.Spec.TaskTemplate.Networks = nil
			stack.updateSwarmService(service)
			web.checkStatus("Failed\nweb Failed: networks changed outside nemo")
		} else {
			containerID := stack.getRunningContainer("web").ID
			_, err := stack.dockerClient.NetworkDisconnect(t.Context(), networkName, client.NetworkDisconnectOptions{Container: containerID})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := stack.dockerClient.NetworkRemove(t.Context(), networkName, client.NetworkRemoveOptions{}); err != nil {
				t.Fatal(err)
			}
			stack.createDefaultNetwork()
			web.checkStatus("Failed\nweb Failed: disconnected from network " + networkName)
		}

		if !web.mustRun("upgrade") {
			t.Error("expected the upgrade to say that it changed something")
		}
		web.checkStatus("Ready")
	})
}

// A service may take the port of one that the bundle does not have any more.
func TestUpgradeServiceThatTakesPort(t *testing.T) {
	const siteYAML = `
services:
  NAME:
    image: busybox:1.37
    command: ["sh", "-c", "echo NAME > /tmp/index.html; exec httpd -f -p 80 -h /tmp"]
    stop_grace_period: 0s
    ports: ["${PORT}:80"]
`
	testOnBothOrchestrators(t, func(t *testing.T, stack *testStack) {
		stack.createDefaultNetwork()
		web := stack.newInstallation("web", strings.ReplaceAll(siteYAML, "NAME", "old"))
		web.parameters["PORT"] = newPort()
		web.mustRun("install")

		web.composeYAML = strings.ReplaceAll(siteYAML, "NAME", "new")
		web.mustRun("upgrade")

		if answer := stack.requestPort(web.parameters["PORT"]); answer != "new\n" {
			t.Errorf("expected the new service to answer on the port, got %q", answer)
		}
		services := stack.listContainers()
		if stack.orchestratorName == "swarm" {
			services = stack.listSwarmServices()
		}
		if len(services) != 1 {
			t.Errorf("expected the new service alone, got %v", services)
		}
	})
}

// Swarm does not change the mode of a service: gill makes it again.
func TestUpgradeServiceMode(t *testing.T) {
	t.Parallel()
	stack := newStack(t, "swarm")
	web := stack.newSleepInstallation()
	web.mustRun("install")
	formerServiceID := stack.getSwarmService("web").ID

	web.composeYAML = strings.Replace(sleepYAML, "    stop_grace_period: 0s\n", "    stop_grace_period: 0s\n    deploy: {mode: global}\n", 1)
	web.mustRun("upgrade")

	service := stack.getSwarmService("web")
	if service.ID == formerServiceID {
		t.Error("expected another Swarm service")
	}
	if service.Spec.Mode.Global == nil {
		t.Errorf("expected a global service, got %+v", service.Spec.Mode)
	}
	web.checkStatus("Ready")
}

// The data of a volume that has no name goes on in the next container, as with docker
// compose. A job begins with a new one.
func TestUpgradeAnonymousVolumes(t *testing.T) {
	t.Parallel()
	stack := newStack(t, "compose")
	stack.createDefaultNetwork()
	web := stack.newInstallation("web", `
services:
  web:
    image: busybox:1.37
    command: ["sh", "-c", "echo $COLOR >> /data/colors; exec sleep 3600"]
    environment: {COLOR: "${COLOR}"}
    volumes: ["/data"]
    stop_grace_period: 0s
  job:
    image: busybox:1.37
    command: ["sh", "-c", "echo $COLOR >> /data/colors; cat /data/colors"]
    environment: {COLOR: "${COLOR}"}
    volumes: ["/data"]
    deploy: {mode: replicated-job}
`)
	web.parameters["COLOR"] = "blue"
	web.mustRun("install")

	web.parameters["COLOR"] = "green"
	web.mustRun("upgrade")

	serviceVolume := stack.getRunningContainer("web").Mounts[0].Name
	jobVolume := stack.listServiceContainers("job", true)[0].Mounts[0].Name
	if colors := stack.runShellInVolume(serviceVolume, "cat /v/colors"); colors != "blue\ngreen\n" {
		t.Errorf("expected the service to have its former data, got %q", colors)
	}
	if colors := stack.readServiceLogs("job"); colors != "green\n" {
		t.Errorf("expected the job to begin with no data, got %q", colors)
	}

	web.mustRun("uninstall")
	for _, volumeName := range []string{serviceVolume, jobVolume} {
		if _, err := stack.dockerClient.VolumeInspect(t.Context(), volumeName, client.VolumeInspectOptions{}); err != nil {
			t.Errorf("expected the uninstall to keep the volume, got %v", err)
		}
		_, _ = stack.dockerClient.VolumeRemove(t.Context(), volumeName, client.VolumeRemoveOptions{})
	}
}

// sidecarYAML is a site, and a service that is in its network.
const sidecarYAML = `
services:
  web:
    image: busybox:1.37
    command: ["sh", "-c", "echo $COLOR > /tmp/index.html; exec httpd -f -p 80 -h /tmp"]
    environment: {COLOR: "${COLOR}"}
    stop_grace_period: 0s
  sidecar:
    image: busybox:1.37
    command: ["sleep", "3600"]
    network_mode: "service:web"
    stop_grace_period: 0s
`

// requestFromSidecar returns what the site answers to the service that is in its network.
func (stack *testStack) requestFromSidecar() string {
	stack.t.Helper()
	sidecarID := stack.getRunningContainer("sidecar").ID
	return stack.runShell("wget -q -O - http://127.0.0.1/", &container.HostConfig{
		NetworkMode: container.NetworkMode("container:" + sidecarID),
	})
}

// A service that is in the network of another is in that of its new container, once the
// other is made again.
func TestUpgradeSidecar(t *testing.T) {
	t.Parallel()
	stack := newStack(t, "compose")
	stack.createDefaultNetwork()
	web := stack.newInstallation("web", sidecarYAML)
	web.parameters["COLOR"] = "blue"
	web.mustRun("install")

	web.parameters["COLOR"] = "green"
	web.mustRun("upgrade")

	if answer := stack.requestFromSidecar(); answer != "green\n" {
		t.Errorf("expected the sidecar to reach the new container, got %q", answer)
	}
	if web.mustRun("upgrade") {
		t.Error("expected a second upgrade to say that it changed nothing")
	}
}
