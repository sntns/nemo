//go:build integration

package main_test

import (
	"testing"
	"time"

	"github.com/moby/moby/api/types/container"
)

// A service starts once those that it depends on are ready, and not before.
func TestInstallOrder(t *testing.T) {
	testOnBothOrchestrators(t, func(t *testing.T, stack *testStack) {
		stack.createDefaultNetwork()
		web := stack.newInstallation("web", `
services:
  db:
    image: busybox:1.37
    command: ["sh", "-c", "sleep 4; touch /tmp/ready; exec sleep 3600"]
    healthcheck: {test: ["CMD", "test", "-e", "/tmp/ready"], interval: 500ms, retries: 30}
    stop_grace_period: 0s
  migrate:
    image: busybox:1.37
    command: ["sleep", "3"]
    depends_on: {db: {condition: service_healthy}}
    deploy: {mode: replicated-job}
  web:
    image: busybox:1.37
    command: ["sleep", "3600"]
    depends_on: {migrate: {condition: service_completed_successfully}}
    stop_grace_period: 0s
`)
		web.mustRun("install")

		databaseStart := parseContainerTime(t, stack.getRunningContainer("db").State.StartedAt)
		jobs := stack.listServiceContainers("migrate", true)
		if len(jobs) != 1 {
			t.Fatalf("expected one run of the job, got %d", len(jobs))
		}
		jobStart := parseContainerTime(t, jobs[0].State.StartedAt)
		jobEnd := parseContainerTime(t, jobs[0].State.FinishedAt)
		siteStart := parseContainerTime(t, stack.getRunningContainer("web").State.StartedAt)
		if wait := jobStart.Sub(databaseStart); wait < 4*time.Second {
			t.Errorf("expected the job to start once the database is healthy, after 4 seconds, got %s", wait)
		}
		if siteStart.Before(jobEnd) {
			t.Errorf("expected web to start after the end of the job, got %s before", jobEnd.Sub(siteStart))
		}
	})
}

func parseContainerTime(t *testing.T, text string) time.Time {
	t.Helper()
	parsedTime, err := time.Parse(time.RFC3339Nano, text)
	if err != nil {
		t.Fatal(err)
	}
	return parsedTime
}

// A site must not start on a database whose migration failed.
func TestInstallAfterFailedDependency(t *testing.T) {
	testOnBothOrchestrators(t, func(t *testing.T, stack *testStack) {
		stack.createDefaultNetwork()
		web := stack.newInstallation("web", `
services:
  migrate:
    image: busybox:1.37
    command: ["sh", "-c", "echo no such table; exit 4"]
    deploy: {mode: replicated-job, restart_policy: {condition: none}}
  web:
    image: busybox:1.37
    command: ["sleep", "3600"]
    depends_on: {migrate: {condition: service_completed_successfully}}
`)

		web.checkFailure("install", "no such table")

		if containers := stack.listServiceContainers("web", true); len(containers) > 0 {
			t.Errorf("expected web not to start, got %d containers", len(containers))
		}
		if _, exists := stack.listSwarmServices()[stack.name+"_web"]; exists {
			t.Error("expected no Swarm service web")
		}
	})
}

func TestUpgradeReplicas(t *testing.T) {
	testOnBothOrchestrators(t, func(t *testing.T, stack *testStack) {
		stack.createDefaultNetwork()
		newYAML := func(replicas string) string {
			return `
services:
  web:
    image: busybox:1.37
    command: ["sleep", "3600"]
    stop_grace_period: 0s
    deploy: {replicas: ` + replicas + `}
`
		}
		web := stack.newInstallation("web", newYAML("1"))
		web.mustRun("install")
		firstID := stack.getRunningContainer("web").ID

		web.composeYAML = newYAML("3")
		web.mustRun("upgrade")

		web.checkStatus("Ready")
		containers := stack.listServiceContainers("web", false)
		if len(containers) != 3 {
			t.Fatalf("expected 3 containers, got %d", len(containers))
		}
		if !hasContainer(containers, firstID) {
			t.Error("expected the first container to go on")
		}

		web.composeYAML = newYAML("1")
		web.mustRun("upgrade")

		web.checkStatus("Ready")
		// Swarm stops the tasks a moment after it has changed the service.
		deadline := time.Now().Add(20 * time.Second)
		for len(stack.listServiceContainers("web", false)) > 1 && time.Now().Before(deadline) {
			time.Sleep(200 * time.Millisecond)
		}
		stack.getRunningContainer("web")
	})
}

func hasContainer(containers []container.InspectResponse, containerID string) bool {
	for _, foundContainer := range containers {
		if foundContainer.ID == containerID {
			return true
		}
	}
	return false
}

// The data that an uninstall keeps are those of the next install.
func TestInstallAgainOnKeptVolume(t *testing.T) {
	testOnBothOrchestrators(t, func(t *testing.T, stack *testStack) {
		stack.createDefaultNetwork()
		web := stack.newInstallation("web", `
services:
  web:
    image: busybox:1.37
    command: ["sh", "-c", "echo start >> /data/starts; cat /data/starts; exec sleep 3600"]
    volumes: ["data:/data"]
    stop_grace_period: 0s
volumes: {data: }
`)
		web.mustRun("install")
		web.mustRun("uninstall")

		web.mustRun("install")

		if printed := stack.readServiceLogs("web"); printed != "start\nstart\n" {
			t.Errorf("expected the file of the first install, with a second line, got %q", printed)
		}
	})
}

// The file of the secret has the name and the mode that the service asks for. A new value
// reaches the service, and the former one is removed.
func TestUpgradeSecret(t *testing.T) {
	testOnBothOrchestrators(t, func(t *testing.T, stack *testStack) {
		stack.createDefaultNetwork()
		web := stack.newInstallation("web", `
services:
  web:
    image: busybox:1.37
    command: ["sh", "-c", "stat -c %a /etc/web/password; cat /etc/web/password; echo; exec sleep 3600"]
    secrets: [{source: password, target: /etc/web/password, mode: 0440}]
    stop_grace_period: 0s
secrets: {password: {environment: PASSWORD}}
`)
		web.credentials = map[string]string{"PASSWORD": "hunter2"}
		web.mustRun("install")
		if printed := stack.readServiceLogs("web"); printed != "440\nhunter2\n" {
			t.Errorf("expected a file of mode 440 with hunter2, got %q", printed)
		}

		web.credentials["PASSWORD"] = "hunter3"
		web.mustRun("upgrade")

		if printed := stack.readServiceLogs("web"); printed != "440\nhunter3\n" {
			t.Errorf("expected a file of mode 440 with hunter3, got %q", printed)
		}
		// Compose has no secret: gill copies the content in the container.
		if secrets := stack.listSecrets(); stack.orchestratorName == "swarm" && len(secrets) != 1 {
			t.Errorf("expected the former secret to go, got %v", secrets)
		}
	})
}
