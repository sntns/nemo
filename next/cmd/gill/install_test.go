//go:build integration

package main_test

import (
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sntns/nemo/next/pkg/labels"
)

// shopYAML is a database that is healthy once it answers, a job that needs it, and a site
// that needs the job.
const shopYAML = `
services:
  db:
    image: busybox:1.37
    command: ["sh", "-c", "cat /motd /run/secrets/password; echo; mkdir -p /data/www && echo $GREETING > /data/www/index.html && exec httpd -f -p 80 -h /data/www"]
    environment: {GREETING: "${GREETING}"}
    volumes: ["data:/data"]
    configs: [{source: motd, target: /motd}]
    secrets: [password]
    healthcheck: {test: ["CMD", "wget", "-q", "-O", "-", "http://127.0.0.1/"], interval: 1s, retries: 5}
    stop_grace_period: 1s
  migrate:
    image: busybox:1.37
    command: ["sh", "-c", "wget -q -O - http://db/"]
    depends_on: {db: {condition: service_healthy}}
    deploy: {mode: replicated-job}
  web:
    image: busybox:1.37
    command: ["sh", "-c", "echo site > /tmp/index.html && exec httpd -f -p 80 -h /tmp"]
    depends_on: {migrate: {condition: service_completed_successfully}}
    ports: ["${PORT}:80"]
    stop_grace_period: 1s
volumes: {data: }
configs: {motd: {content: "hello ${GREETING}"}}
secrets: {password: {environment: PASSWORD}}
`

// newShopInstallation makes the network of the stack, and describes the installation web of
// the shop.
func (stack *testStack) newShopInstallation() *testInstallation {
	stack.t.Helper()
	stack.createDefaultNetwork()
	web := stack.newInstallation("web", shopYAML)
	web.parameters["GREETING"] = "one"
	web.parameters["PORT"] = newPort()
	web.credentials = map[string]string{"PASSWORD": "hunter2"}
	web.outputs = map[string]string{"url": "http://web/${GREETING}"}
	return web
}

// sleepYAML is a service with a volume.
const sleepYAML = `
services:
  web:
    image: busybox:1.37
    command: ["sleep", "${SECONDS}"]
    stop_grace_period: 0s
    volumes: ["data:/data"]
volumes: {data: }
`

// newSleepInstallation makes the network of the stack, and describes the installation web of
// a service that sleeps.
func (stack *testStack) newSleepInstallation() *testInstallation {
	stack.t.Helper()
	stack.createDefaultNetwork()
	web := stack.newInstallation("web", sleepYAML)
	web.parameters["SECONDS"] = "3600"
	return web
}

func TestInstall(t *testing.T) {
	testOnBothOrchestrators(t, func(t *testing.T, stack *testStack) {
		web := stack.newShopInstallation()
		web.checkStatus("Failed\ndb Failed: missing\nmigrate Failed: missing\nweb Failed: missing")

		result := web.run("install")
		if result.Code != 0 {
			t.Fatalf("expected the install to end well, got %+v\n%s", result, stack.formatEvents())
		}
		if result.Unchanged {
			t.Error("expected the install to say that it changed something")
		}
		if string(result.Outputs["url"]) != "http://web/one" {
			t.Errorf("expected the output http://web/one, got %q", result.Outputs["url"])
		}

		web.checkStatus("Ready")
		if databaseLogs := stack.readServiceLogs("db"); !strings.Contains(databaseLogs, "hello onehunter2") {
			t.Errorf("expected the database to read its config and its secret, got %q", databaseLogs)
		}
		if jobLogs := stack.readServiceLogs("migrate"); !strings.Contains(jobLogs, "one") {
			t.Errorf("expected the job to reach the database, got %q", jobLogs)
		}
		if answer := stack.requestPort(web.parameters["PORT"]); !strings.Contains(answer, "site") {
			t.Errorf("expected the published port to answer site, got %q", answer)
		}
		checkInstallationLabels(t, stack, "container", stack.listContainers())
		checkInstallationLabels(t, stack, "service", stack.listSwarmServices())
		checkInstallationLabels(t, stack, "config", stack.listConfigs())
		checkInstallationLabels(t, stack, "secret", stack.listSecrets())
		checkInstallationLabels(t, stack, "volume", stack.listVolumes())
	})
}

// checkInstallationLabels checks that objects are those of the installation web.
func checkInstallationLabels(t *testing.T, stack *testStack, kind string, foundLabels map[string]map[string]string) {
	t.Helper()
	for objectName, objectLabels := range foundLabels {
		if objectLabels[labels.Installation] != "web" {
			t.Errorf("expected %s %s to be of the installation web, got %v", kind, objectName, objectLabels)
		}
		if objectLabels[labels.Bundle] == "" {
			t.Errorf("expected %s %s to name its bundle, got %v", kind, objectName, objectLabels)
		}
		if objectLabels[labels.Orchestrator] != stack.orchestratorName {
			t.Errorf("expected %s %s to be of %s, got %v", kind, objectName, stack.orchestratorName, objectLabels)
		}
	}
}

func TestInstallWithoutChange(t *testing.T) {
	testOnBothOrchestrators(t, func(t *testing.T, stack *testStack) {
		web := stack.newSleepInstallation()
		if !web.mustRun("install") {
			t.Error("expected the first install to say that it changed something")
		}

		installStart := time.Now()
		if web.mustRun("install") {
			t.Errorf("expected the second install to say that it changed nothing, got\n%s", stack.formatEvents())
		}
		if installDuration := time.Since(installStart); installDuration > 5*time.Second {
			t.Errorf("expected the second install to take less than 5 s, got %s", installDuration)
		}
	})
}

func TestInstallJobWithoutReplicas(t *testing.T) {
	testOnBothOrchestrators(t, func(t *testing.T, stack *testStack) {
		stack.createDefaultNetwork()
		web := stack.newInstallation("web", `
services:
  migrate:
    image: busybox:1.37
    command: ["true"]
    deploy: {mode: replicated-job, replicas: 0}
`)
		web.parameters["nemo-timeout"] = "10s"

		web.mustRun("install")

		web.checkStatus("Ready")
	})
}

// Two installations of one bundle in a stack do not touch each other, even if they have a
// config of the same name and content.
func TestInstallBundleTwice(t *testing.T) {
	const databaseYAML = `
services:
  NAME:
    image: busybox:1.37
    command: ["sleep", "3600"]
    stop_grace_period: 0s
    configs: [settings]
configs: {settings: {content: same}}
`
	testOnBothOrchestrators(t, func(t *testing.T, stack *testStack) {
		stack.createDefaultNetwork()
		orders := stack.newInstallation("orders-db", strings.ReplaceAll(databaseYAML, "NAME", "orders"))
		orders.bundleName = "database"
		users := stack.newInstallation("users-db", strings.ReplaceAll(databaseYAML, "NAME", "users"))
		users.bundleName = "database"
		orders.mustRun("install")
		ordersContainerID := stack.getRunningContainer("orders").ID

		users.mustRun("install")
		users.mustRun("upgrade")
		users.mustRun("uninstall")

		if containerID := stack.getRunningContainer("orders").ID; containerID != ordersContainerID {
			t.Errorf("expected the container %s of orders to go on, got %s", ordersContainerID, containerID)
		}
		orders.checkStatus("Ready")
		orders.mustRun("uninstall")
		if configs := stack.listConfigs(); len(configs) > 0 {
			t.Errorf("expected no config left, got %v", configs)
		}
	})
}

// The name of a service is one in a stack: a second installation that has it is refused.
func TestInstallServiceOfAnotherInstallation(t *testing.T) {
	const ordersYAML = `
services:
  orders:
    image: busybox:1.37
    command: ["sleep", "3600"]
    stop_grace_period: 0s
    configs: [settings]
configs: {settings: {content: same}}
`
	testOnBothOrchestrators(t, func(t *testing.T, stack *testStack) {
		stack.createDefaultNetwork()
		orders := stack.newInstallation("orders-db", ordersYAML)
		orders.mustRun("install")
		ordersContainerID := stack.getRunningContainer("orders").ID
		others := stack.newInstallation("others-db", ordersYAML)

		others.checkFailure("install", "orders")
		others.mustRun("uninstall")

		if containerID := stack.getRunningContainer("orders").ID; containerID != ordersContainerID {
			t.Errorf("expected the container %s of orders to go on, got %s", ordersContainerID, containerID)
		}
		orders.checkStatus("Ready")
		orders.mustRun("uninstall")
		if configs := stack.listConfigs(); len(configs) > 0 {
			t.Errorf("expected no config left, got %v", configs)
		}
	})
}

// Another runtime, as Porter, gives neither the settings nor the version of the contract:
// gill makes the network itself, which the installations of a stack share, and says what it
// does in plain text.
func TestInstallWithoutNemo(t *testing.T) {
	testOnBothOrchestrators(t, func(t *testing.T, stack *testStack) {
		web := stack.newInstallation("web", strings.ReplaceAll(sleepYAML, "data", "web-data"))
		web.parameters["SECONDS"] = "3600"
		web.withoutNemo = true
		apiYAML := strings.ReplaceAll(sleepYAML, "web:", "api:")
		api := stack.newInstallation("api", strings.ReplaceAll(apiYAML, "data", "api-data"))
		api.parameters["SECONDS"] = "3600"
		api.withoutNemo = true
		networkName := stack.getDefaultNetworkName()

		web.mustRun("install")
		api.mustRun("install")
		if networkNames := stack.listNetworkNames(); !slices.Equal(networkNames, []string{networkName}) {
			t.Errorf("expected both to share the network %s, got %v", networkName, networkNames)
		}

		web.mustRun("uninstall")
		if networkNames := stack.listNetworkNames(); !slices.Equal(networkNames, []string{networkName}) {
			t.Errorf("expected the network to stay for api, got %v", networkNames)
		}
		api.checkStatus("Ready")

		api.mustRun("uninstall")
		if networkNames := stack.listNetworkNames(); len(networkNames) > 0 {
			t.Errorf("expected the network to go with the last installation, got %v", networkNames)
		}

		expectedLines := []string{
			"network " + networkName + ": done created",
			"service web: done 1/1 running",
			"network " + networkName + ": unchanged kept, still in use",
			"network " + networkName + ": done removed",
		}
		for _, expectedLine := range expectedLines {
			if !strings.Contains(stack.formatEvents(), expectedLine) {
				t.Errorf("expected gill to print %q, got\n%s", expectedLine, stack.formatEvents())
			}
		}
	})
}

func TestUninstall(t *testing.T) {
	testOnBothOrchestrators(t, func(t *testing.T, stack *testStack) {
		web := stack.newShopInstallation()
		web.mustRun("install")

		if !web.mustRun("uninstall") {
			t.Error("expected the uninstall to say that it changed something")
		}

		stack.checkNoServiceLeft()
		if configs := stack.listConfigs(); len(configs) > 0 {
			t.Errorf("expected no config, got %q", slices.Sorted(maps.Keys(configs)))
		}
		if secrets := stack.listSecrets(); len(secrets) > 0 {
			t.Errorf("expected no secret, got %q", slices.Sorted(maps.Keys(secrets)))
		}
		if volumes := stack.listVolumes(); len(volumes) != 1 {
			t.Errorf("expected the data to stay, got the volumes %q", slices.Sorted(maps.Keys(volumes)))
		}
		if networkNames := stack.listNetworkNames(); len(networkNames) != 1 {
			t.Errorf("expected the network of nemo to stay, got %q", networkNames)
		}
		if web.mustRun("uninstall") {
			t.Error("expected a second uninstall to say that it changed nothing")
		}
	})
}
