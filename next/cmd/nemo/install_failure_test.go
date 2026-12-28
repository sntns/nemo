package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/records"
	"github.com/sntns/nemo/next/pkg/records/file"
)

func assertNoFolder(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("expected no folder %s, got the error %v", path, err)
	}
}

// lockRecords locks the records that a stack has in the home, until the end of the test.
func (env *testEnv) lockRecords(stackName string) {
	env.t.Helper()
	recordsStore := file.New(filepath.Join(env.home, stackName, "records"))
	lockID, err := recordsStore.Lock(env.t.Context(), records.LockInfo{
		ID:        "1",
		Operation: "up",
		Who:       "ana@mac",
	})
	if err != nil {
		env.t.Fatal(err)
	}
	env.t.Cleanup(func() { _ = recordsStore.Unlock(env.t.Context(), lockID) })
}

// Nothing was started: the saved manifest is as it was before the command.
func TestInstallationInstallLocked(t *testing.T) {
	tests := []struct {
		name string
		args []string
	}{
		{
			name: "installation to add",
			args: []string{"addon"},
		},
		{
			name: "installation that runs already",
			args: []string{"api", "--param", "log-level=debug"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t)
			env.mustRun("stack", "import", env.writeFile("shop.yaml", shopYAML))
			env.mustRun("up")
			manifestBefore := env.mustRun("stack", "inspect").stdout
			env.lockRecords("shop")

			args := append([]string{"installation", "install"}, tc.args...)
			args = append(args, "--lock-timeout", "0s")
			if tc.args[0] == "addon" {
				args = append(args, "--bundle", env.addonAddress())
			}
			result := env.mustFail("stack shop is locked", args...)
			assertNotContains(t, result.stderr, "nemo installation uninstall")
			if manifestAfter := env.mustRun("stack", "inspect").stdout; manifestAfter != manifestBefore {
				t.Errorf("expected the saved manifest unchanged, got:\n%s", manifestAfter)
			}
		})
	}
}

func TestInstallationInstallLockedInNewStack(t *testing.T) {
	env := newTestEnv(t)
	env.mustRun("stack", "import", env.writeFile("shop.yaml", shopYAML))
	env.lockRecords("tools")
	env.mustFail("stack tools is locked", "installation", "install", "addon", "--bundle", env.addonAddress(), "--stack", "tools", "--orchestrator", "swarm", "--lock-timeout", "0s")
	stacks := env.mustRun("stack", "ls").stdout
	assertNotContains(t, stacks, "tools")
	assertContains(t, stacks, "saved (current)")
}

// The installer failed: the command says how to give the installation up, if the command
// added it.
func TestInstallationInstallFailed(t *testing.T) {
	const expectedHint = "warning: shop: installation addon is saved in the manifest of stack shop: the next nemo up will install it again. To give it up, run nemo installation uninstall addon"
	env := newTestEnv(t)
	env.mustRun("stack", "import", env.writeFile("shop.yaml", shopYAML))
	env.mustRun("up")
	for _, installation := range []string{"addon", "api"} {
		env.handleInstaller(installation, func(context.Context, driver.Operation, event.Sink) driver.Exit {
			return driver.Exit{Code: 1, Message: "no"}
		})
	}

	result := env.mustFail("addon: install failed", "installation", "install", "addon", "--bundle", env.addonAddress())
	assertContains(t, result.stderr, expectedHint)
	assertContains(t, env.mustRun("stack", "inspect").stdout, "name: addon")

	result = env.mustFail("api: upgrade failed", "installation", "install", "api")
	assertNotContains(t, result.stderr, "nemo installation uninstall")
}

// The command says to run it again: --orchestrator is then that of the stack that it
// created.
func TestInstallationInstallAgainInNewStack(t *testing.T) {
	env := newTestEnv(t)
	env.handleInstaller("addon", func(context.Context, driver.Operation, event.Sink) driver.Exit {
		return driver.Exit{Code: 1, Message: "no"}
	})
	installArgs := []string{"installation", "install", "addon", "--bundle", env.addonAddress(), "--stack", "tools", "--orchestrator", "swarm"}
	env.mustFail("addon: install failed", installArgs...)

	env.handleInstaller("addon", succeedInstaller)
	env.mustRun(installArgs...)

	installArgs[len(installArgs)-1] = "compose"
	env.mustFail("stack tools already exists with --orchestrator swarm", installArgs...)
}
