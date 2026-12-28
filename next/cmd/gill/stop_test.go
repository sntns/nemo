//go:build integration

package main_test

import (
	"testing"
)

// nemo stops the installer at a ^C: it ends by itself, before Docker kills it.
func TestStopInstall(t *testing.T) {
	testOnBothOrchestrators(t, func(t *testing.T, stack *testStack) {
		stack.createDefaultNetwork()
		web := stack.newInstallation("web", `
services:
  web:
    image: busybox:1.37
    command: ["sleep", "3600"]
    stop_grace_period: 0s
    healthcheck: {test: ["CMD", "false"], interval: 60s, start_period: 60s}
`)

		result := web.runUntilEvent("install", "0/1")

		if result.Code != 1 {
			t.Errorf("expected gill to end with the code 1, got %+v", result)
		}
		web.mustRun("uninstall")
		stack.checkNoServiceLeft()
	})
}

// gill is stopped while Swarm goes on with its update. The next one follows it to its end,
// even if it has nothing to change.
func TestUpgradeDuringSwarmUpdate(t *testing.T) {
	t.Parallel()
	stack := newStack(t, "swarm")
	stack.createDefaultNetwork()
	web := stack.newInstallation("web", `
services:
  web:
    image: busybox:1.37
    command: ["sh", "-c", "test $COLOR = blue || { sleep 6; echo $COLOR is no color; exit 6; }; exec sleep 3600"]
    environment: {COLOR: "${COLOR}"}
    stop_grace_period: 0s
    deploy:
      restart_policy: {condition: none}
      update_config: {failure_action: rollback, monitor: 15s}
      rollback_config: {monitor: 1s}
`)
	web.parameters["COLOR"] = "blue"
	web.mustRun("install")
	web.parameters["COLOR"] = "teapot"
	web.runUntilEvent("upgrade", "/1 running") // 0/1 or 1/1: the update has begun

	web.checkFailure("upgrade", "Swarm rolled back the update")
}

// gill is stopped between a service and the one that shares its network, which is still in
// that of the container that is gone.
func TestUpgradeSidecarAfterStoppedUpgrade(t *testing.T) {
	t.Parallel()
	stack := newStack(t, "compose")
	stack.createDefaultNetwork()
	web := stack.newInstallation("web", sidecarYAML)
	web.parameters["COLOR"] = "blue"
	web.mustRun("install")
	web.parameters["COLOR"] = "green"
	web.runUntilEvent("upgrade", "service:web working 0/1 running")

	web.mustRun("upgrade")

	if answer := stack.requestFromSidecar(); answer != "green\n" {
		t.Errorf("expected the sidecar to reach the new container, got %q", answer)
	}
}
