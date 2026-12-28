package main

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sntns/nemo/next/cli/stack/store"
	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/records"
)

// blockInstaller makes the installer of an installation wait. started receives a value
// when the installer starts, and the installer ends when release is closed.
func (env *testEnv) blockInstaller(installation string, exit driver.Exit) (started chan struct{}, release chan struct{}) {
	started = make(chan struct{}, 10)
	release = make(chan struct{})
	env.handleInstaller(installation, func(context.Context, driver.Operation, event.Sink) driver.Exit {
		started <- struct{}{}
		<-release
		return exit
	})
	return started, release
}

// startCommand runs a command line in the background.
func (env *testEnv) startCommand(args ...string) chan commandResult {
	result := make(chan commandResult, 1)
	go func() { result <- env.runCommand(args...) }()
	return result
}

// An up that starts during an upgrade must not install the former manifest again.
func TestUpDuringUpgrade(t *testing.T) {
	// Given an upgrade that runs
	env := newTestEnv(t)
	env.clock = time.Now
	env.mustRun("stack", "import", env.writeFile("shop.yaml", shopYAML))
	env.mustRun("up")
	started, release := env.blockInstaller("api", driver.Exit{})
	upgradeArgs := []string{"installation", "upgrade", "api", "--param", "log-level=debug"}
	upgrade := env.startCommand(upgradeArgs...)
	<-started

	// When an up starts, and waits for the upgrade
	up := env.startCommand("up")
	time.Sleep(300 * time.Millisecond)
	close(release)
	assertSucceeded(t, upgradeArgs, <-upgrade)
	upResult := <-up
	assertSucceeded(t, []string{"up"}, upResult)

	// Then it says for whom it waited, and keeps the parameter of the upgrade
	assertContains(t, upResult.stderr, "shop: waiting: the stack is locked by nemo installation upgrade, run by ")
	stackRecords, _, err := env.newEngine().GetRecords(t.Context(), env.parseStack(shopYAML))
	if err != nil {
		t.Fatal(err)
	}
	logLevel := stackRecords.Installations["api"].Inputs.Parameters["log-level"]
	if !logLevel.Equal(records.NewPlainInput("debug")) {
		t.Errorf("expected the installed log level debug, got %+v", logLevel)
	}
	assertContains(t, env.mustRun("stack", "inspect").stdout, "log-level: debug")
}

// An installation that an up is about to install is not one that was never installed.
func TestUninstallDuringUp(t *testing.T) {
	// Given an up that installs database, and then api
	env := newTestEnv(t)
	env.clock = time.Now
	env.mustRun("stack", "import", env.writeFile("shop.yaml", shopYAML))
	started, release := env.blockInstaller("database", driver.Exit{
		Outputs: map[string][]byte{"url": []byte("postgres://shop_database:5432")},
	})
	up := env.startCommand("up")
	<-started

	// When api is uninstalled
	uninstallArgs := []string{"installation", "uninstall", "api"}
	uninstall := env.startCommand(uninstallArgs...)
	time.Sleep(300 * time.Millisecond)
	close(release)
	assertSucceeded(t, []string{"up"}, <-up)
	uninstallResult := <-uninstall
	assertSucceeded(t, uninstallArgs, uninstallResult)

	// Then api is uninstalled after the up, and is no longer in the saved manifest
	assertNotContains(t, uninstallResult.stderr, "never installed")
	actions := env.modifyingActions()
	if !slices.Equal(actions[len(actions)-1:], []string{"uninstall api"}) {
		t.Errorf("expected api uninstalled after the up, got %v", actions)
	}
	assertNotContains(t, env.mustRun("stack", "inspect").stdout, "name: api")
}

func TestTwoInstallsAtOnce(t *testing.T) {
	env := newTestEnv(t)
	env.clock = time.Now
	env.pushBundle("docker://registry.example.com/shop/cache", "1.0.0", map[string]any{})
	env.handleInstaller("cache", succeedInstaller)
	addonArgs := []string{"installation", "install", "addon", "--bundle", env.addonAddress(), "--stack", "tools", "--orchestrator", "swarm"}
	cacheArgs := []string{"installation", "install", "cache", "--bundle", "registry.example.com/shop/cache:1.0.0", "--stack", "tools", "--orchestrator", "swarm"}

	// One of them creates the stack, and the other one waits, then adds its installation.
	addon := env.startCommand(addonArgs...)
	cache := env.startCommand(cacheArgs...)
	assertSucceeded(t, addonArgs, <-addon)
	assertSucceeded(t, cacheArgs, <-cache)
	assertContains(t, env.mustRun("stack", "inspect", "tools").stdout, "name: addon", "name: cache")
}

// The commands that change a saved stack wait for the one that has it. The others, and
// those on a file, do not.
func TestSavedManifestLocked(t *testing.T) {
	env := newTestEnv(t)
	shopFile := env.writeFile("shop.yaml", shopYAML)
	env.mustRun("stack", "import", shopFile)
	env.mustRun("up")
	lockInfo := records.LockInfo{
		ID:        "01JOTHER",
		Operation: "up",
		Who:       "ana@mac",
		Created:   time.Now(),
	}
	unlockManifest, err := store.New(env.home).Lock(t.Context(), "shop", lockInfo, 0, event.Discard)
	if err != nil {
		t.Fatal(err)
	}
	manifestBefore := env.mustRun("stack", "inspect").stdout
	actionCount := len(env.modifyingActions())

	lockedCommands := [][]string{
		{"up"},
		{"down"},
		{"installation", "install", "addon", "--bundle", env.addonAddress()},
		{"installation", "upgrade", "api"},
		{"installation", "uninstall", "web"},
		{"stack", "import", shopFile},
		{"stack", "set", "--param", "region=eu6"},
		{"stack", "rm", "shop", "--force"},
	}
	for _, args := range lockedCommands {
		t.Run(strings.Join(args[:min(2, len(args))], " "), func(t *testing.T) {
			lockedArgs := append(slices.Clone(args), "--lock-timeout", "0s")
			result := env.runCommand(lockedArgs...)
			assertFailed(t, lockedArgs, result, "stack shop is locked by nemo up, run by ana@mac since ")
			// The lock ends with its nemo: there is nothing to unlock.
			assertNotContains(t, result.stderr, "nemo stack unlock")
		})
	}
	if manifestAfter := env.mustRun("stack", "inspect").stdout; manifestAfter != manifestBefore {
		t.Errorf("expected the saved manifest unchanged, got:\n%s", manifestAfter)
	}
	if actions := env.modifyingActions()[actionCount:]; len(actions) > 0 {
		t.Errorf("expected no action, got %v", actions)
	}

	freeCommands := [][]string{
		{"up", "--dry-run"},
		{"down", "--dry-run"},
		{"status"},
		{"stack", "ls"},
		{"installation", "runs", "web"},
		{"up", "-f", shopFile},
		{"installation", "uninstall", "web", "-f", shopFile},
	}
	for _, args := range freeCommands {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			assertSucceeded(t, args, env.runCommand(args...))
		})
	}

	unlockManifest()
	env.mustRun("up", "--lock-timeout", "0s")
}

// A mistake in a name leaves nothing in the home.
func TestLockOfUnknownStack(t *testing.T) {
	env := newTestEnv(t)
	env.mustFail("stack shpo not found", "up", "--stack", "shpo")
	env.mustFail("stack shpo not found", "stack", "rm", "shpo")
	env.mustFail("stack shpo not found", "installation", "install", "addon", "--bundle", env.addonAddress(), "--stack", "shpo")
	assertNoFolder(t, env.home+"/shpo")
}
