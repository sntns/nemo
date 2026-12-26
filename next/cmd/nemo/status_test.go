package main

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/engine"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/orchestrator"
	"github.com/sntns/nemo/next/pkg/orchestrator/orchestratortest"
	"github.com/sntns/nemo/next/pkg/records"
	"github.com/sntns/nemo/next/pkg/status"
)

// serveShopServices puts the services of shop on the target, with web degraded.
func (env *testEnv) serveShopServices() {
	env.target.AddService("shop", newRunningService("database", "postgres"), "ready to accept connections\n")
	env.serveServices(newRunningService("api", "api"))
	env.target.AddService("shop", orchestrator.Service{
		Installation: "web",
		Name:         "nginx",
		State:        "degraded",
		Running:      1,
		Desired:      2,
	}, "\x1b[32mGET\x1b[0m /\r\n50%\r100%\n")
}

// serveHealthyShop puts on the target every service that the bundles of shop
// declare.
func (env *testEnv) serveHealthyShop() {
	for installation, service := range map[string]string{
		"api":      "api",
		"database": "postgres",
		"web":      "nginx",
	} {
		env.serveServices(newRunningService(installation, service))
	}
}

func TestStatusMissingService(t *testing.T) {
	env := newTestEnv(t)
	shopFile := env.writeFile("shop.yaml", shopYAML)
	env.mustRun("up", "-f", shopFile)
	env.serveServices(newRunningService("database", "postgres"), newRunningService("web", "nginx"))
	assertContains(t, env.mustRun("status", "-f", shopFile).stdout, "api      api           missing  0/1\n", "shop is not ready: 1 of 3 services is not ready.")

	// After a failed upgrade, the target may run the services of the version
	// before: none is reported missing.
	env.handleInstaller("api", func(context.Context, driver.Operation, event.Sink) driver.Exit {
		return driver.Exit{Code: 1}
	})
	env.runCommand("up", "-f", shopFile, "api")
	assertContains(t, env.mustRun("status", "-f", shopFile).stdout, "upgrade failed")
	assertNotContains(t, env.mustRun("status", "-f", shopFile).stdout, "missing")

	env.handleInstaller("api", succeedInstaller)
	env.mustRun("down", "-f", shopFile, "api")
	assertNotContains(t, env.mustRun("status", "-f", shopFile).stdout, "missing")
}

func TestStatus(t *testing.T) {
	env := newTestEnv(t)
	shopFile := env.writeFile("shop.yaml", shopYAML)
	env.mustRun("up", "-f", shopFile)
	env.serveShopServices()
	// A status needs no secret.
	if err := os.Unsetenv("SHOP_TLS_KEY"); err != nil {
		t.Fatal(err)
	}
	env.handleInstaller("api", func(context.Context, driver.Operation, event.Sink) driver.Exit {
		return driver.Exit{Code: 1}
	})
	env.runCommand("up", "-f", shopFile, "api")
	operationCount := len(env.driver.Operations())

	result := env.mustRun("status", "-f", shopFile)
	if installerRuns := len(env.driver.Operations()) - operationCount; installerRuns != 0 || result.stderr != "" {
		t.Errorf("expected no installer and an empty stderr, got %d installers and %q", installerRuns, result.stderr)
	}
	const expected = `INSTALLATION  VERSION  LAST RUN           WHEN                 SERVICES  STATE
api           1.4.0    upgrade failed     2026-12-22 12:03:04  1/1       Ready
database      16.2.0   install succeeded  2026-12-22 12:03:04  1/1       Ready
web           1.4.0    install succeeded  2026-12-22 12:03:04  0/1       Not ready

SERVICE  INSTALLATION  STATE     READY
nginx    web           degraded  1/2

shop is not ready: the last run of api did not succeed; 1 of 3 services is not ready.
  To see why, run: nemo installation runs api -f SHOP
`
	// The table shows the local time and the path of the test.
	stdout := strings.ReplaceAll(result.stdout, env.clock().Local().Format("15:04:05"), "12:03:04")
	stdout = strings.ReplaceAll(stdout, shopFile, "SHOP")
	if stdout != expected {
		t.Errorf("expected\n%s\ngot\n%s", expected, stdout)
	}

	webStatus := env.mustRun("status", "web", "-f", shopFile).stdout
	if !strings.Contains(webStatus, "nginx") || strings.Contains(webStatus, "database") {
		t.Errorf("expected the status of web alone, got\n%s", webStatus)
	}
	env.mustFail("installation wbe not found", "status", "wbe", "-f", shopFile)

	var report engine.StatusReport
	jsonStatus := env.mustRun("status", "-f", shopFile, "--format", "json").stdout
	if err := json.Unmarshal([]byte(jsonStatus), &report); err != nil {
		t.Fatal(err)
	}
	api, web := report.Installations[0], report.Installations[2]
	if api.State != status.Ready || api.ReadyServices != 1 || api.ServiceCount != 1 {
		t.Errorf("expected api Ready with 1 service of 1, got %+v", api)
	}
	if web.State != engine.StateNotReady || web.ReadyServices != 0 || web.ServiceCount != 1 {
		t.Errorf("expected web Not ready with 0 services of 1, got %+v", web)
	}
	if len(report.Installations) != 3 || report.Installations[0].LastRun.Status != records.Failed || len(report.Services) != 3 || report.Records.Location == "" {
		t.Errorf("expected three installations, the first failed, three services and a records location, got %+v", report)
	}
}

func TestStatusWithoutRecords(t *testing.T) {
	env := newTestEnv(t)
	env.serveShopServices()
	shopFile := env.writeFile("shop.yaml", shopYAML)
	assertContains(t, env.mustRun("status", "-f", shopFile).stdout, "database      —        not in the records  —     1/1       Ready", "nginx", "no records found for stack shop")

	env.mustRun("up", "-f", shopFile)
	env.target = orchestratortest.NewFakeTarget(records.TargetID{Kind: "swarm", ID: "p7q1"})
	otherTarget := env.mustRun("status", "-f", shopFile).stdout
	assertContains(t, otherTarget, "shop is not installed on this target, swarm p7q1, but on swarm k2x9")
	assertNotContains(t, otherTarget, "nothing of shop is installed")
}

func TestStatusLargeStack(t *testing.T) {
	env := newTestEnv(t)
	shopFile := env.createLargeStack()
	env.mustRun("up", "-f", shopFile)

	// A stack that is ready fits on one screen.
	ready := env.mustRun("status", "-f", shopFile).stdout
	if lineCount := strings.Count(ready, "\n"); lineCount > 24 {
		t.Errorf("expected at most 24 lines, got %d:\n%s", lineCount, ready)
	}
	assertContains(t, ready, "catalog", "5/5", "\nshop is ready: 20 installations, 100 services ready.\n")
	assertNotContains(t, ready, "SERVICE  INSTALLATION")

	allServices := env.mustRun("status", "-f", shopFile, "--all").stdout
	if strings.Count(allServices, "running") != 100 {
		t.Errorf("expected --all to list 100 running services, got\n%s", allServices)
	}

	env.serveServices(orchestrator.Service{
		Installation: "catalog",
		Name:         "catalog_worker",
		State:        "restarting",
		Running:      0,
		Desired:      2,
	})
	notReady := env.mustRun("status", "-f", shopFile).stdout
	assertContains(t, notReady, "5/6", "catalog_worker  catalog       restarting  0/2\n", "\nshop is not ready: 1 of 101 services is not ready.\n")
	assertNotContains(t, notReady, "running")
	assertContains(t, env.mustRun("status", "-f", shopFile, "orders").stdout, "\norders is ready: 5 services ready.\n")
}

func TestStatusAfterUninstall(t *testing.T) {
	env := newTestEnv(t)
	shopFile := env.writeFile("shop.yaml", shopYAML)
	env.mustRun("up", "-f", shopFile)
	env.mustRun("down", "-f", shopFile, "web")
	assertNotContains(t, env.mustRun("status", "-f", shopFile).stdout, "web")
	assertContains(t, env.mustRun("status", "-f", shopFile, "--all").stdout, "web", "uninstall succeeded")
	assertContains(t, env.mustRun("status", "-f", shopFile, "web").stdout, "uninstall succeeded")

	env.mustRun("down", "-f", shopFile)
	stdout := env.mustRun("status", "-f", shopFile).stdout
	if expected := "shop is not installed.\n"; stdout != expected {
		t.Errorf("expected %q, got %q", expected, stdout)
	}
}

// The bundle was not built by nemo: it gives its status in its own words.
func TestStatusThirdPartyBundle(t *testing.T) {
	env := newTestEnv(t)
	t.Setenv("VENDOR_TOKEN", "s3cret")
	bundleStatus := ""
	env.handleInstaller("legacy", func(_ context.Context, op driver.Operation, events event.Sink) driver.Exit {
		switch op.Action {
		case "status":
			events.Emit(event.Event{Kind: event.Log, Text: bundleStatus})
		case "io.cnab.status":
			return driver.Exit{Outputs: map[string][]byte{"status": []byte(bundleStatus)}}
		}
		return driver.Exit{}
	})
	shopFile := env.writeFile("shop.yaml", "schemaVersion: 1\nname: shop\ntarget: {orchestrator: swarm}\ninstallations:\n  - {name: legacy, bundle: {repository: vendor.example.com/legacy, version: 2.3.0}}\n")

	tests := []struct {
		name           string
		action         string
		status         string
		expectedOutput string
	}{
		{
			name:           "status action with free text",
			action:         "status",
			status:         "3 nodes, all ready",
			expectedOutput: "Status of legacy:\n  3 nodes, all ready\n\nnemo cannot tell whether shop is ready: read the status of legacy above.\n",
		},
		{
			name:           "ready",
			action:         "io.cnab.status",
			status:         `{"status":"Ready"}`,
			expectedOutput: "—         Ready\n\nshop is ready: 1 installation.\n",
		},
		{
			name:           "pending with a message",
			action:         "io.cnab.status",
			status:         `{"status":"Pending","message":"migrating"}`,
			expectedOutput: "Pending\n\nStatus of legacy:\n  Pending: migrating\n\nshop is not ready: legacy reports Pending.\n",
		},
		{
			name:           "failed component",
			action:         "io.cnab.status",
			status:         `{"status":"Ready","components":{"db":{"status":"Failed\nnow"}}}`,
			expectedOutput: "Ready\n\nStatus of legacy:\n  Ready\n  db Failed now\n\nshop is not ready: legacy reports Failed now.\n",
		},
		{
			name:           "status that is not JSON",
			action:         "io.cnab.status",
			status:         "deployed",
			expectedOutput: "Status of legacy:\n  deployed\n\nnemo cannot tell whether shop is ready: read the status of legacy above.\n",
		},
		{
			name:           "failed with a message",
			action:         "io.cnab.status",
			status:         `{"status":"Failed","message":"1 of 3 nodes is down"}`,
			expectedOutput: "Failed\n\nStatus of legacy:\n  Failed: 1 of 3 nodes is down\n\nshop is not ready: legacy reports Failed.\n",
		},
	}
	for _, tc := range tests {
		env.pushBundle("docker://vendor.example.com/legacy", "2.3.0", map[string]any{
			"actions": map[string]any{tc.action: map[string]any{}},
		})
		t.Run(tc.name, func(t *testing.T) {
			up := []string{"up", "-f", shopFile}
			assertSucceeded(t, up, env.runCommand(up...))
			bundleStatus = tc.status

			statusArgs := []string{"status", "-f", shopFile}
			result := env.runCommand(statusArgs...)
			assertSucceeded(t, statusArgs, result)
			t.Log("\n" + result.stdout)
			if !strings.HasSuffix(result.stdout, tc.expectedOutput) {
				t.Errorf("expected the output to end with\n%s\ngot\n%s", tc.expectedOutput, result.stdout)
			}
		})
	}
}
