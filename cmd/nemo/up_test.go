package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sntns/nemo/pkg/driver"
	"github.com/sntns/nemo/pkg/engine"
	"github.com/sntns/nemo/pkg/errdefs"
	"github.com/sntns/nemo/pkg/event"
	"github.com/sntns/nemo/pkg/manifest"
	"github.com/sntns/nemo/pkg/plan"
	"github.com/sntns/nemo/pkg/records"
	"github.com/sntns/nemo/pkg/records/file"
	"github.com/sntns/nemo/pkg/target"
)

func TestStackImport(t *testing.T) {
	env := newTestEnv(t)
	manifestWithState := strings.Replace(shopYAML, "remote:", "records: ./state\nremote:", 1)
	shopFile := env.writeFile("shop.yaml", manifestWithState+legacyYAML)
	t.Setenv("VENDOR_TOKEN", "v")
	uninstallToken := ""
	env.handleInstaller("legacy", func(_ context.Context, op driver.Operation, _ event.Sink) driver.Exit {
		if op.Action == "uninstall" {
			uninstallToken = op.Environment["VENDOR_TOKEN"]
		}
		return driver.Exit{}
	})
	env.mustRun("stack", "import", shopFile)

	// The stack is now used by its name, from any folder and without its file.
	if err := os.Remove(shopFile); err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())
	env.mustRun("up", "--stack", "shop")
	if _, err := os.Stat(filepath.Join(env.dir, "state", "shop", "stack.json")); err != nil {
		t.Fatalf("expected the records where the imported file put them: %v", err)
	}
	assertContains(t, env.mustRun("status", "--stack", "shop").stdout, "database", "install succeeded")

	countBeforeDown := len(env.modifyingActions())
	assertContains(t, env.mustRun("down", "--stack", "shop").stderr, "legacy: uninstalled", "database: uninstalled")
	downActions := env.modifyingActions()[countBeforeDown:]
	if len(downActions) != 4 || slices.Index(downActions, "uninstall api") > slices.Index(downActions, "uninstall database") {
		t.Fatalf("expected four uninstalls with api before database, got %v", downActions)
	}
	if uninstallToken != "v" {
		t.Fatal("expected the uninstall of legacy to get its credential from the stored manifest")
	}
}

func TestStackRunFromFile(t *testing.T) {
	env := newTestEnv(t)
	shopFile := env.writeFile("shop.yaml", shopYAML)
	env.mustRun("up", "-f", shopFile)
	if _, err := os.Stat(filepath.Join(env.home, "shop", "manifest.yaml")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected up -f to leave no manifest, got %v", err)
	}

	for _, verb := range [][]string{
		{"up"},
		{"down"},
		{"status"},
		{"logs", "web"},
		{"installation", "uninstall", "web"},
	} {
		t.Run(strings.Join(verb, " ")+" by name", func(t *testing.T) {
			args := append(verb, "--stack", "shop")
			result := env.runCommand(args...)
			assertFailed(t, args, result, "stack shop has no saved manifest, because it was run from a file: give the file with -f FILE, or save it with nemo stack import FILE")
		})
	}

	env.mustFail("stack shpo not found: to list the stacks, run nemo stack ls", "down", "--stack", "shpo")
	env.mustFail("no current stack", "up")
	assertContains(t, env.mustRun("stack", "ls").stdout, "shop", "not saved", "up succeeded")
	env.mustRun("down", "-f", shopFile)
	env.mustRun("down", "-f", shopFile, "--rmi", "all")
	env.mustRun("up", "-f", shopFile)
	env.mustRun("stack", "rm", "shop", "--force")
	assertNotContains(t, env.mustRun("stack", "ls").stdout, "shop")
}

const webYAML = "  - name: web\n    bundle: {version: 1.4.0}\n"

func TestUpPlan(t *testing.T) {
	env := newTestEnv(t)
	shopFile := env.writeFile("shop.yaml", shopYAML)
	assertContains(t, env.mustRun("up", "-f", shopFile).stderr, "plan: web: install\n", "plan: network shop_default: create\n", "api: installed")

	secondUp := env.mustRun("up", "-f", shopFile)
	assertContains(t, secondUp.stderr, "plan: web: upgrade\n", "plan: api: upgrade\n", "database: unchanged", "api: upgraded")

	env.writeFile("shop.yaml", strings.Replace(shopYAML, "log-level: info", "log-level: debug", 1))
	assertContains(t, env.mustRun("up", "-f", shopFile).stderr, "plan: api: upgrade, parameter log-level: info → debug\n")

	env.writeFile("shop.yaml", strings.Replace(shopYAML, webYAML, "", 1))
	countBeforeDryRun := len(env.modifyingActions())
	dryRun := env.mustRun("up", "-f", shopFile, "--dry-run")
	assertContains(t, dryRun.stdout, "  web       uninstall  removed from shop.yaml", "  database  upgrade\n")
	if len(env.modifyingActions()) != countBeforeDryRun {
		t.Fatal("expected a dry run to run no installer")
	}
	assertContains(t, env.mustRun("up", "-f", shopFile).stderr, "plan: web: uninstall, removed from shop.yaml", "web: uninstalled")
	assertNotContains(t, secondUp.stderr+secondUp.stdout, env.home)
}

func TestUpAndDownUnknownInstallation(t *testing.T) {
	env := newTestEnv(t)
	shopFile := env.writeFile("shop.yaml", shopYAML)
	env.mustRun("up", "-f", shopFile)
	env.mustFail("apii", "up", "-f", shopFile, "apii")
	env.mustFail("apii", "down", "-f", shopFile, "apii")
}

func TestDownNothingInstalled(t *testing.T) {
	env := newTestEnv(t)
	result := env.mustRun("down", "-f", env.writeFile("shop.yaml", shopYAML))
	assertContains(t, result.stderr, "nothing to uninstall")
	assertNotContains(t, result.stderr, env.home)
}

func TestUpInstallFailure(t *testing.T) {
	env := newTestEnv(t)
	shopFile := env.writeFile("shop.yaml", shopYAML)
	var failOnce sync.Once
	env.handleInstaller("database", func(context.Context, driver.Operation, event.Sink) driver.Exit {
		exit := driver.Exit{Outputs: map[string][]byte{"url": []byte("postgres://x")}}
		failOnce.Do(func() { exit = driver.Exit{Code: 2, Message: "disk full"} })
		return exit
	})

	// Only the dependants of database are not run.
	result := env.mustFail("error: shop: database: install failed: disk full; not run: api. Fix the problem, then run the same command again.\n", "up", "-f", shopFile)
	assertContains(t, result.stderr, "database: install failed: disk full", "api: not run: database failed", "web: installed")
	assertContains(t, env.mustRun("up", "-f", shopFile, "--dry-run").stdout, "last install failed")
	env.mustRun("up", "-f", shopFile)
}

func TestUpMissingBundles(t *testing.T) {
	env := newTestEnv(t)
	env.registry.Untag("docker://registry.example.com/shop/api:1.4.0")
	env.registry.Untag("docker://registry.example.com/shop/web:1.4.0")
	result := env.mustFail("shop/api:1.4.0", "up", "-f", env.writeFile("shop.yaml", shopYAML))
	assertContains(t, result.stderr, "shop/web:1.4.0")
}

func TestUpLockedStack(t *testing.T) {
	env := newTestEnv(t)
	env.clock = time.Now
	shopFile := env.writeFile("shop.yaml", shopYAML)
	env.mustRun("up", "-f", shopFile)
	recordsStore := file.New(filepath.Join(env.home, "shop", "records"))
	lockID, err := recordsStore.Lock(t.Context(), records.LockInfo{
		ID:        "01JHOLDER",
		Operation: "up",
		Who:       "ana@mac",
		PID:       4211,
		Created:   time.Date(2026, 12, 22, 12, 3, 0, 0, time.Local),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = recordsStore.Unlock(context.WithoutCancel(t.Context()), lockID) }()

	result := env.mustFail("stack shop is locked by nemo up, run by ana@mac (pid 4211) since 2026-12-22 12:03:00", "up", "-f", shopFile, "--lock-timeout", "1s")
	assertContains(t, result.stderr, "01JHOLDER", "timeout 1s")
	if waitLines := strings.Count(result.stderr, "waiting:"); waitLines != 1 {
		t.Errorf("expected the wait to be printed once, got %d times", waitLines)
	}
}

func TestUpInstallerStillRunning(t *testing.T) {
	env := newTestEnv(t)
	shopFile := env.writeFile("shop.yaml", shopYAML)
	env.mustRun("up", "-f", shopFile)
	env.driver.AddRunObject(driver.RunObject{
		RunReference: driver.RunReference{
			Stack:        "shop",
			Installation: "api",
			RunID:        "01JG3KILLED",
			Target:       target.Identity{Kind: "swarm", ID: "k2x9"},
		},
		Action:    "upgrade",
		Modifies:  true,
		State:     driver.StateRunning,
		CreatedAt: time.Date(2026, 12, 22, 12, 3, 0, 0, time.UTC),
	}, driver.Exit{})

	stderr := env.mustFail("api: the installer is still running (nemo-run.shop.api.", "up", "-f", shopFile, "--lock-timeout", "300ms").stderr
	assertContains(t, stderr, "waiting: the upgrade of api is still running (nemo-run.shop.api.", "or stop it with: fake stop nemo-run.shop.api.")
	assertNotContains(t, stderr, "api: api's")
}

func TestUpCanceled(t *testing.T) {
	env := newTestEnv(t)
	shopFile := env.writeFile("shop.yaml", shopYAML)
	env.mustRun("up", "-f", shopFile, "database", "web")
	ctx, cancel := context.WithCancel(t.Context())
	env.handleInstaller("api", func(ctx context.Context, _ driver.Operation, _ event.Sink) driver.Exit {
		cancel()
		<-ctx.Done()
		return driver.Exit{Code: 143, Message: "stopped"}
	})

	result := env.runCommandContext(ctx, "up", "-f", shopFile, "api")
	if !result.failed {
		t.Fatal("expected an interrupted up to fail, got success")
	}
	assertContains(t, result.stderr, "error: shop: canceled: api")
	assertContains(t, result.stderr, ". Run the same command again to continue.\n")

	env.handleInstaller("api", succeedInstaller)
	assertContains(t, env.mustRun("up", "-f", shopFile, "--dry-run").stdout, "last install canceled")
}

func TestUpUninstallMissingCredential(t *testing.T) {
	env := newTestEnv(t)
	t.Setenv("VENDOR_TOKEN", "v")
	shopFile := env.writeFile("shop.yaml", shopYAML+legacyYAML)
	env.mustRun("up", "-f", shopFile)

	// legacy is dropped from the manifest, and its credential with it.
	env.writeFile("shop.yaml", shopYAML)
	env.mustFail("Pass --credential vendor-token=env:VARIABLE", "up", "-f", shopFile)
	var output struct {
		Error       string
		Diagnostics []struct {
			Severity string
			Subject  string
			Summary  string
		}
	}
	stdout := env.mustFail("legacy", "up", "-f", shopFile, "--format", "json").stdout
	if err := json.Unmarshal([]byte(stdout), &output); err != nil {
		t.Fatal(err)
	}
	if len(output.Diagnostics) != 1 || output.Diagnostics[0].Subject != "legacy" {
		t.Fatalf("expected one diagnostic about legacy, got %+v", output)
	}
	// The flag that the error names exists.
	env.mustRun("up", "-f", shopFile, "--credential", "vendor-token=env:VENDOR_TOKEN")
}

func TestUpFormatJSON(t *testing.T) {
	env := newTestEnv(t)
	shopFile := env.writeFile("shop.yaml", shopYAML)
	up := env.mustRun("up", "-f", shopFile, "--format", "json")
	// A CI job still needs the progress in its log.
	assertContains(t, up.stderr, "api: installed")
	var result engine.Result
	if err := json.Unmarshal([]byte(up.stdout), &result); err != nil {
		t.Fatal(err)
	}
	if len(result.Nodes) != 4 || result.Records.Origin != "NEMO_HOME" {
		t.Fatalf("expected four nodes and records from NEMO_HOME, got %+v", result)
	}
	assertNotContains(t, env.mustRun("status", "-f", shopFile, "--format", "json").stdout, `"Installation"`, `"Name"`)
}

func TestInstallationInvokeMissingCredential(t *testing.T) {
	env := newTestEnv(t)
	shopFile := env.writeFile("shop.yaml", shopYAML)
	env.mustRun("up", "-f", shopFile)
	if err := os.Unsetenv("SHOP_TLS_KEY"); err != nil {
		t.Fatal(err)
	}
	result := env.mustFail("web: io.cnab.status: credential tls-key: environment variable SHOP_TLS_KEY is not set", "installation", "invoke", "web", "io.cnab.status", "-f", shopFile)
	assertNotContains(t, result.stderr, "invalid", "s3cr3t")
	assertContains(t, env.mustRun("status", "-f", shopFile).stdout, "install succeeded")
}

func TestUpLostHome(t *testing.T) {
	env := newTestEnv(t)
	shopFile := env.writeFile("shop.yaml", shopYAML)
	env.mustRun("up", "-f", shopFile)
	if err := os.RemoveAll(env.home); err != nil {
		t.Fatal(err)
	}
	assertContains(t, env.mustRun("status", "-f", shopFile).stdout, "no records found for stack shop")
	assertContains(t, env.mustRun("up", "-f", shopFile, "--dry-run").stdout, "  web       install\n")
}

func TestStackInspect(t *testing.T) {
	env := newTestEnv(t)
	override := "    override: |\n      services: {web: {deploy: {replicas: 2}}}\ninstaller:\n  driver: docker\n"
	env.mustRun("stack", "import", env.writeFile("shop.yaml", shopYAML+override), "--name", "shop2")
	inspected := env.mustRun("stack", "inspect").stdout
	assertContains(t, inspected, "schemaVersion: 1", "name: shop2", "replicas: 2")

	// What inspect prints can be imported again.
	env.mustRun("stack", "import", env.writeFile("printed.yaml", inspected), "--name", "shop3")
	assertContains(t, env.mustRun("stack", "inspect").stdout, "name: shop3", "replicas: 2")
}

func TestInstallationInstallStackFromFile(t *testing.T) {
	for name, content := range map[string]string{
		"records in the home": shopYAML,
		"records elsewhere":   shopYAML + "records: ./elsewhere\n",
	} {
		t.Run(name, func(t *testing.T) {
			env := newTestEnv(t)
			shopFile := env.writeFile("shop.yaml", content)
			env.mustRun("up", "-f", shopFile)
			install := []string{"installation", "install", "addon", "--bundle", env.addonAddress(), "-f", shopFile}
			assertContains(t, env.mustRun(install...).stderr, "warning: shop: installation addon is not in shop.yaml: the next nemo up with this file will uninstall it")

			// The user's file is never written.
			data, err := os.ReadFile(shopFile)
			if err != nil || string(data) != content {
				t.Fatalf("expected the file unchanged, got %v:\n%s", err, data)
			}
			assertContains(t, env.mustRun("up", "-f", shopFile).stderr, "addon: uninstalled")
			env.mustRun(install...)
			assertContains(t, env.mustRun("installation", "uninstall", "addon", "-f", shopFile).stderr, "addon: uninstalled")
		})
	}
}

func TestInstallationInstallImportedStack(t *testing.T) {
	env := newTestEnv(t)
	env.mustRun("stack", "import", env.writeFile("shop.yaml", shopYAML))
	env.mustRun("up")
	env.mustRun("installation", "install", "addon", "--bundle", env.addonAddress())
	assertContains(t, env.mustRun("stack", "inspect").stdout, "file: oci:")
	assertContains(t, env.mustRun("up").stderr, "addon: upgraded")
	assertContains(t, env.mustRun("down", "--stack", "shop").stderr, "addon: uninstalled")
}

func TestInstallNewStack(t *testing.T) {
	env := newTestEnv(t)
	env.mustFail("stack tools not found", "installation", "install", "addon", "--bundle", env.addonAddress(), "--stack", "tools")
	env.mustRun("installation", "install", "addon", "--bundle", env.addonAddress(), "--stack", "tools", "--orchestrator", "compose")
	assertContains(t, env.mustRun("stack", "ls").stdout, "tools  saved (current)")
	env.mustRun("up")
	env.mustRun("installation", "uninstall", "addon")
	assertNotContains(t, env.mustRun("stack", "inspect").stdout, "addon")
}

func TestInstallFailureStoredManifest(t *testing.T) {
	env := newTestEnv(t)
	env.mustRun("stack", "import", env.writeFile("shop.yaml", shopYAML))
	env.handleInstaller("addon", func(context.Context, driver.Operation, event.Sink) driver.Exit {
		return driver.Exit{Code: 1, Message: "no"}
	})
	// A failed install stays in the manifest, so that it can be uninstalled.
	env.mustFail("addon", "installation", "install", "addon", "--bundle", env.addonAddress())
	assertContains(t, env.mustRun("stack", "inspect").stdout, "addon")
	env.mustFail("addon", "installation", "uninstall", "addon")
	assertContains(t, env.mustRun("stack", "inspect").stdout, "addon")

	env.handleInstaller("addon", succeedInstaller)
	env.mustRun("installation", "uninstall", "addon")
	assertNotContains(t, env.mustRun("stack", "inspect").stdout, "addon")
}

func TestUpInvalidManifest(t *testing.T) {
	env := newTestEnv(t)
	tests := []struct {
		name          string
		content       string
		expectedError string
	}{
		{
			name:          "bundle without version",
			content:       strings.Replace(shopYAML, "bundle: {version: 1.4.0}\n    parameters", "bundle: {}\n    parameters", 1),
			expectedError: "bad.yaml: api: bundle: version is required",
		},
		{
			name:          "unknown field",
			content:       strings.Replace(shopYAML, "name: shop", "name: shop\nhistroy: 3", 1),
			expectedError: "histroy",
		},
		{
			name:          "unknown schema version",
			content:       strings.Replace(shopYAML, "schemaVersion: 1", "schemaVersion: 2", 1),
			expectedError: "schemaVersion 2 is not supported: this version of nemo only supports 1",
		},
		{
			name:          "unknown orchestrator",
			content:       strings.Replace(shopYAML, "orchestrator: swarm", "orchestrator: swarn", 1),
			expectedError: "swarn: this version of nemo has compose, kubernetes, swarm",
		},
	}
	for _, tc := range tests {
		args := []string{"up", "-f", env.writeFile("bad.yaml", tc.content)}
		t.Run(tc.name, func(t *testing.T) {
			result := env.runCommand(args...)
			assertFailed(t, args, result, tc.expectedError)
		})
	}
	if actions := env.modifyingActions(); len(actions) != 0 {
		t.Fatalf("expected no installer to run, got %v", actions)
	}
}

func TestUpEventsAreLive(t *testing.T) {
	env := newTestEnv(t)
	var recorder event.Recorder
	var eventsDuringAPI []event.Event
	env.handleInstaller("api", func(context.Context, driver.Operation, event.Sink) driver.Exit {
		eventsDuringAPI = recorder.Events()
		return driver.Exit{}
	})
	stack := env.parseStack(shopYAML)
	_, err := env.newEngine().Up(t.Context(), stack, engine.UpOptions{Events: &recorder})
	if err != nil {
		t.Fatal(err)
	}

	isDatabaseDone := func(nodeEvent event.Event) bool {
		return nodeEvent.NodeID == "installation:database" && nodeEvent.Resource == "" && nodeEvent.Status == event.Done
	}
	if !slices.ContainsFunc(eventsDuringAPI, isDatabaseDone) {
		t.Fatalf("expected the end of database before api ran, got %+v", eventsDuringAPI)
	}
}

func TestApplyStalePlan(t *testing.T) {
	env := newTestEnv(t)
	shopFile := env.writeFile("shop.yaml", shopYAML)
	env.mustRun("up", "-f", shopFile)
	stackManifest, err := manifest.Load(shopFile)
	if err != nil {
		t.Fatal(err)
	}
	stackManifest.Installations[1].Parameters["log-level"] = manifest.NewLiteralValue("debug")
	stack := engine.Stack{Manifest: stackManifest}
	stalePlan, err := env.newEngine().PlanUp(t.Context(), stack, engine.UpOptions{Policy: plan.PolicyOnChange})
	if err != nil {
		t.Fatal(err)
	}

	// Another command changes the stack after the plan was made.
	env.mustRun("installation", "install", "addon", "--bundle", env.addonAddress(), "-f", shopFile)
	countBeforeApply := len(env.modifyingActions())
	_, err = env.newEngine().Apply(t.Context(), stack, stalePlan, engine.ApplyOptions{})
	if !errors.Is(err, errdefs.ErrConflict) || !strings.Contains(err.Error(), "Plan again") || len(env.modifyingActions()) != countBeforeApply {
		t.Fatalf("expected a conflict and no installer, got %v, ran %v", err, env.modifyingActions()[countBeforeApply:])
	}
}

func TestEngineInvalidCalls(t *testing.T) {
	env := newTestEnv(t)
	stackManifest, err := manifest.Decode([]byte(shopYAML), env.dir)
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		call func() error
	}{
		{
			name: "up with another name than the manifest's",
			call: func() error {
				_, err := env.newEngine().PlanUp(t.Context(), engine.Stack{Manifest: stackManifest, Name: "other"}, engine.UpOptions{})
				return err
			},
		},
		{
			name: "statuses without the on change policy",
			call: func() error {
				_, err := env.newEngine().PlanUp(t.Context(), engine.Stack{Manifest: stackManifest}, engine.UpOptions{CheckStatuses: true})
				return err
			},
		},
		{
			name: "down without manifest",
			call: func() error {
				_, err := env.newEngine().Down(t.Context(), engine.Stack{Name: "shop"}, engine.DownOptions{})
				return err
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.call(); !errors.Is(err, errdefs.ErrInvalid) {
				t.Errorf("expected error %v, got %v", errdefs.ErrInvalid, err)
			}
		})
	}
}

func TestUpChangedSecret(t *testing.T) {
	env := newTestEnv(t)
	env.pushBundle("docker://registry.example.com/shop/pay", "1.0.0", map[string]any{
		"definitions": map[string]any{"secret": map[string]any{"type": "string", "writeOnly": true}},
		"parameters":  map[string]any{"payment-key": map[string]any{"definition": "secret", "destination": map[string]any{"env": "PAYMENT_KEY"}}},
		"credentials": map[string]any{"bank-token": map[string]any{"env": "BANK_TOKEN"}},
	})
	env.handleInstaller("pay", succeedInstaller)
	payFile := env.writeFile("pay.yaml", `schemaVersion: 1
name: pay
remote: docker://registry.example.com/shop/{{ .Component }}:{{ .Version }}
target: {orchestrator: swarm}
installations:
  - name: pay
    bundle: {version: 1.0.0}
    parameters: {payment-key: {env: PAY_KEY}}
    credentials: [{name: bank-token, source: {env: BANK}}]
`)
	t.Setenv("BANK", "one")
	t.Setenv("PAY_KEY", "one")
	env.mustRun("up", "-f", payFile)

	t.Setenv("PAY_KEY", "two")
	assertContains(t, env.mustRun("up", "-f", payFile).stderr, "parameter payment-key changed")
	t.Setenv("BANK", "two")
	assertContains(t, env.mustRun("up", "-f", payFile).stderr, "credential bank-token changed")
}

func TestStackWithDamagedRecords(t *testing.T) {
	env := newTestEnv(t)
	env.mustRun("up", "-f", env.writeFile("shop.yaml", shopYAML))
	env.mustRun("up", "-f", env.writeFile("blog.yaml", strings.Replace(shopYAML, "name: shop\n", "name: blog\n", 1)))
	blogRecords := filepath.Join(env.home, "blog", "records")
	if err := os.WriteFile(filepath.Join(blogRecords, "stack.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}

	assertContains(t, env.mustRun("stack", "ls").stdout, "unreadable records", "up succeeded")
	damaged := blogRecords + ": the records of stack blog are damaged: unexpected end of JSON input. Restore a copy of the records, or move them away: the next up will create new records"
	env.mustFail(damaged, "status", "-f", filepath.Join(env.dir, "blog.yaml"))
	assertContains(t, env.mustRun("stack", "ls", "--format", "json").stdout, `"error"`, `"name": "shop"`)
	env.mustFail("are damaged", "stack", "rm", "blog")
	env.mustFail("are damaged", "stack", "rm", "blog", "--target", "swarm:k2x9", "--force")
	env.mustRun("stack", "rm", "blog", "--force")
	assertNotContains(t, env.mustRun("stack", "ls").stdout, "blog")
}

func TestUpLargeStack(t *testing.T) {
	env := newTestEnv(t)
	shopFile := env.createLargeStack()
	env.mustRun("up", "-f", shopFile)
	content, err := os.ReadFile(shopFile)
	if err != nil {
		t.Fatal(err)
	}
	env.pushBundle("docker://registry.example.com/shop/search", "1.5.0", newDependentBundle("ledger", "search"))
	changed := strings.Replace(string(content), "{name: search, bundle: {version: 1.4.0}}", "{name: search, bundle: {version: 1.5.0}, parameters: {log-level: debug}}", 1)
	env.writeFile("shop.yaml", changed)

	dryRun := env.mustRun("up", "-f", shopFile, "--dry-run").stdout
	assertContains(t, dryRun, "  ledger     upgrade\n", "  search     upgrade  bundle 1.4.0 → 1.5.0; parameter log-level: none → debug\n")
	for line := range strings.Lines(dryRun) {
		if len(line) > 100 {
			t.Errorf("expected lines of at most 100 bytes, got %s", line)
		}
	}
	jsonPlan := env.mustRun("up", "-f", shopFile, "--dry-run", "--format", "json").stdout
	assertContains(t, jsonPlan, `"installation:ledger"`, `"code": "converge"`, `"code": "known after apply"`)

	for _, installation := range []string{"search", "users"} {
		env.handleInstaller(installation, func(context.Context, driver.Operation, event.Sink) driver.Exit {
			return driver.Exit{Code: 1, Message: "the installer exited with code 1"}
		})
	}
	env.mustFail("error: shop: search, users: upgrade failed: the installer exited with code 1. Fix the problem, then run the same command again.\n", "up", "-f", shopFile)

	env.handleInstaller("ledger", func(context.Context, driver.Operation, event.Sink) driver.Exit {
		return driver.Exit{Code: 1, Message: "disk full"}
	})
	env.mustFail("error: shop: ledger: upgrade failed: disk full; not run: accounts, billing, cart, ", "up", "-f", shopFile)
	assertContains(t, env.mustRun("status", "-f", shopFile).stdout, "shop is not ready: the last run of ledger, search, users did not succeed.\n  To see why, run: nemo installation runs ledger -f "+shopFile+"\n")
}

func TestParallel(t *testing.T) {
	tests := []struct {
		name                 string
		flags                []string
		expectedRunningCount int
	}{
		{
			name:                 "default",
			expectedRunningCount: 2,
		},
		{
			name:                 "one at once",
			flags:                []string{"--parallel", "1"},
			expectedRunningCount: 1,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t)
			shopFile := env.writeFile("shop.yaml", shopYAML)
			var mutex sync.Mutex
			runningCount := 0
			maxRunningCount := 0
			countInstaller := func(context.Context, driver.Operation, event.Sink) driver.Exit {
				mutex.Lock()
				runningCount++
				maxRunningCount = max(maxRunningCount, runningCount)
				mutex.Unlock()
				time.Sleep(200 * time.Millisecond)
				mutex.Lock()
				runningCount--
				mutex.Unlock()
				return driver.Exit{Outputs: map[string][]byte{"url": []byte("postgres://shop_database:5432")}}
			}
			// Neither waits for the other
			env.handleInstaller("database", countInstaller)
			env.handleInstaller("web", countInstaller)

			for _, commandName := range []string{"up", "down"} {
				maxRunningCount = 0
				env.mustRun(append([]string{commandName, "-f", shopFile}, tc.flags...)...)
				if maxRunningCount != tc.expectedRunningCount {
					t.Errorf("nemo %s: expected %d installers at once, got %d", commandName, tc.expectedRunningCount, maxRunningCount)
				}
			}
		})
	}
}
