package main

import (
	"context"
	"slices"
	"testing"

	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/orchestrator/orchestratortest"
	"github.com/sntns/nemo/next/pkg/records"
)

func TestStackRemoveInstalled(t *testing.T) {
	env := newTestEnv(t)
	shopFile := env.writeFile("shop.yaml", shopYAML)
	env.mustRun("up", "-f", shopFile)
	env.mustFail("stack shop is still installed: api, database, web on swarm k2x9\n  Uninstall the stack first: nemo down -f FILE\n  To remove the records without uninstalling anything: nemo stack rm shop --force", "stack", "rm", "shop")

	env.mustRun("stack", "import", shopFile)
	env.mustFail("nemo down --stack shop\n  To remove the records", "stack", "rm", "shop")
	assertContains(t, env.mustRun("stack", "ls").stdout, "shop")
	assertContains(t, env.mustRun("stack", "rm", "shop", "--force").stderr, "warning: shop: the records are removed, but nothing is uninstalled: api, database, web on swarm k2x9")
	assertNotContains(t, env.mustRun("stack", "ls").stdout, "shop")

	env.mustRun("stack", "import", shopFile)
	env.mustRun("up")
	env.mustRun("down")
	env.mustRun("stack", "rm", "shop")
	assertNotContains(t, env.mustRun("stack", "ls").stdout, "shop")
}

func TestStackRemoveHalfInstalled(t *testing.T) {
	env := newTestEnv(t)
	for _, installation := range []string{"database", "web"} {
		env.handleInstaller(installation, func(context.Context, driver.Operation, event.Sink) driver.Exit {
			return driver.Exit{Code: 1}
		})
	}
	env.runCommand("up", "-f", env.writeFile("shop.yaml", shopYAML))
	// A failed install may have left something on the target.
	env.mustFail("stack shop is still installed: database, web on swarm k2x9", "stack", "rm", "shop")
}

func TestInstallationUninstallNeverInstalled(t *testing.T) {
	env := newTestEnv(t)
	env.mustRun("stack", "import", env.writeFile("shop.yaml", shopYAML))
	// The stack was imported and not brought up yet.
	assertContains(t, env.mustRun("installation", "uninstall", "web").stderr, "warning: shop: installation web was never installed: it is removed from the saved manifest of stack shop")
	assertNotContains(t, env.mustRun("stack", "inspect").stdout, "name: web")
	env.mustRun("up")

	// An installation that was added to the manifest since the last up.
	addon := "  - {name: addon, bundle: {file: \"" + env.addonAddress() + "\"}}\n"
	env.mustRun("stack", "import", env.writeFile("shop.yaml", shopYAML+addon))
	actionCount := len(env.modifyingActions())
	result := env.mustRun("installation", "uninstall", "addon", "--format", "json")
	assertContains(t, result.stderr, "installation addon was never installed")
	assertContains(t, result.stdout, `"nodes": []`)
	assertNotContains(t, env.mustRun("stack", "inspect").stdout, "addon")
	env.mustRun("up")
	if actions := env.modifyingActions()[actionCount:]; slices.Contains(actions, "install addon") {
		t.Errorf("expected no install of addon, got %v", actions)
	}
}

func TestInstallationUninstallAlreadyUninstalled(t *testing.T) {
	env := newTestEnv(t)
	shopFile := env.writeFile("shop.yaml", shopYAML)
	env.mustRun("stack", "import", shopFile)
	env.mustRun("up")
	env.mustRun("installation", "install", "addon", "--bundle", env.addonAddress())
	// An up of the file uninstalls addon, which stays in the stored manifest.
	env.mustRun("up", "-f", shopFile)
	assertContains(t, env.mustRun("installation", "uninstall", "addon").stderr, "installation addon is already uninstalled: it is removed from the saved manifest of stack shop")
	assertNotContains(t, env.mustRun("stack", "inspect").stdout, "addon")
	env.mustFail("installation addon is already uninstalled", "installation", "uninstall", "addon")
	env.mustFail("installation adon not found in the records", "installation", "uninstall", "adon")
}

func TestInstallationUninstallOtherTarget(t *testing.T) {
	env := newTestEnv(t)
	env.mustRun("stack", "import", env.writeFile("shop.yaml", shopYAML))
	env.mustRun("up")
	env.target = orchestratortest.NewFakeTarget(records.TargetID{Kind: "swarm", ID: "p7q1"})

	actionCount := len(env.modifyingActions())
	assertContains(t, env.mustRun("installation", "uninstall", "web").stderr, "installation web is still installed on swarm k2x9: it stays in the saved manifest of stack shop, and the next nemo up will install it on this target again")
	if actions := env.modifyingActions()[actionCount:]; len(actions) > 0 {
		t.Errorf("expected no action, got %v", actions)
	}
	assertContains(t, env.mustRun("stack", "inspect").stdout, "name: web")
}
