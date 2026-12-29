package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sntns/nemo/pkg/orchestrator/orchestratortest"
	"github.com/sntns/nemo/pkg/records"
)

// writeShopFile writes the manifest of shop with this host.
func (env *testEnv) writeShopFile(shopYAML, host string) string {
	env.t.Helper()
	return env.writeFile("shop.yaml", strings.Replace(shopYAML, "  orchestrator: swarm\n", "  orchestrator: swarm\n  host: "+host+"\n", 1))
}

func (env *testEnv) serveTwoHosts() {
	env.targetsByHost = map[string]*orchestratortest.FakeTarget{
		"ssh://vm1": orchestratortest.NewFakeTarget(records.TargetID{Kind: "swarm", ID: "k2x9"}),
		"ssh://vm2": orchestratortest.NewFakeTarget(records.TargetID{Kind: "swarm", ID: "p7q1"}),
	}
}

func TestDownFromFormerHost(t *testing.T) {
	// Given a stack whose manifest gives another host than at its first up
	env := newTestEnv(t)
	env.serveTwoHosts()
	shopFile := env.writeShopFile(shopYAML, "ssh://vm1")
	env.mustRun("up", "-f", shopFile)
	env.writeShopFile(shopYAML, "ssh://vm2")

	// Then each command that changes it gives the command to remove what stays
	expectedWarning := "the stack is also installed on swarm k2x9 at ssh://vm1 (api, database, web): only swarm p7q1 will change"
	expectedCommand := "To remove it from there: nemo down -f " + shopFile + " --host ssh://vm1 --target swarm:k2x9"
	assertContains(t, env.mustRun("down", "-f", shopFile).stderr, "nothing to uninstall", expectedWarning, expectedCommand)
	dryRun := env.mustRun("up", "-f", shopFile, "--dry-run")
	assertContains(t, dryRun.stdout+dryRun.stderr, expectedWarning, expectedCommand)
	assertContains(t, env.mustRun("up", "-f", shopFile).stderr, expectedWarning, expectedCommand)
	assertContains(t, env.mustRun("up", "-f", shopFile).stderr, expectedWarning, expectedCommand)

	// When this command runs, then the stack only stays on the new host
	assertContains(t, env.mustRun("down", "-f", shopFile, "--host", "ssh://vm1", "--target", "swarm:k2x9", "--dry-run").stdout, "uninstall")
	actionCount := len(env.modifyingActions())
	env.mustRun("down", "-f", shopFile, "--host", "ssh://vm1", "--target", "swarm:k2x9")
	if actions := env.modifyingActions()[actionCount:]; len(actions) != 3 {
		t.Errorf("expected three uninstalls, got %q", actions)
	}
	assertContains(t, env.mustRun("status", "-f", shopFile).stdout, "upgrade succeeded")
	assertNotContains(t, env.mustRun("up", "-f", shopFile).stderr, "also installed")
}

func TestDownFromFormerHostOfSavedStack(t *testing.T) {
	env := newTestEnv(t)
	env.serveTwoHosts()
	env.mustRun("stack", "import", "--yes", env.writeShopFile(shopYAML, "ssh://vm1"))
	env.mustRun("up")
	env.mustRun("stack", "import", "--yes", env.writeShopFile(shopYAML, "ssh://vm2"))

	assertContains(t, env.mustRun("up").stderr, "To remove it from there: nemo down --host ssh://vm1 --target swarm:k2x9")
	env.mustRun("down", "--host", "ssh://vm1")

	// The saved manifest keeps its own host.
	assertContains(t, env.mustRun("stack", "inspect").stdout, "ssh://vm2")
	assertNotContains(t, env.mustRun("up").stderr, "also installed")
}

// The manifest gives another place for the records and another host: the home still has the
// records of the former host.
func TestDownFromFormerHostWithRecordsInHome(t *testing.T) {
	env := newTestEnv(t)
	env.serveTwoHosts()
	shopFile := env.writeShopFile(shopYAML, "ssh://vm1")
	env.mustRun("up", "-f", shopFile)
	env.writeShopFile(bucketYAML, "ssh://vm2")
	env.mustRun("up", "-f", shopFile)

	actionCount := len(env.modifyingActions())
	env.mustRun("down", "-f", shopFile, "--host", "ssh://vm1")

	if actions := env.modifyingActions()[actionCount:]; len(actions) != 3 {
		t.Errorf("expected three uninstalls, got %q", actions)
	}
}

// Another machine has the address now, and the stack was never installed there.
func TestDownFromReplacedHost(t *testing.T) {
	env := newTestEnv(t)
	env.serveTwoHosts()
	shopFile := env.writeShopFile(shopYAML, "ssh://vm1")
	env.mustRun("up", "-f", shopFile)
	env.targetsByHost["ssh://vm1"] = orchestratortest.NewFakeTarget(records.TargetID{Kind: "swarm", ID: "z1"})

	actionCount := len(env.modifyingActions())
	assertContains(t, env.mustRun("down", "-f", shopFile, "--host", "ssh://vm1").stderr, "nothing to uninstall")
	if actions := env.modifyingActions()[actionCount:]; len(actions) != 0 {
		t.Errorf("expected no action, got %q", actions)
	}
}

// The former address leads to the new machine now, where the stack is in use.
func TestDownFromFormerHostThatLeadsToCurrentTarget(t *testing.T) {
	env := newTestEnv(t)
	env.serveTwoHosts()
	shopFile := env.writeShopFile(shopYAML, "ssh://vm1")
	env.mustRun("up", "-f", shopFile)
	env.writeShopFile(shopYAML, "ssh://vm2")
	env.mustRun("up", "-f", shopFile)
	env.targetsByHost["ssh://vm1"] = env.targetsByHost["ssh://vm2"]

	const expectedError = "this address leads to swarm p7q1, not to swarm:k2x9: nothing was changed"
	actionCount := len(env.modifyingActions())
	env.mustFail(expectedError, "down", "-f", shopFile, "--host", "ssh://vm1", "--target", "swarm:k2x9", "--dry-run")
	env.mustFail(expectedError, "down", "-f", shopFile, "--host", "ssh://vm1", "--target", "swarm:k2x9")
	if actions := env.modifyingActions()[actionCount:]; len(actions) != 0 {
		t.Errorf("expected no action, got %q", actions)
	}
}

// A variable of the shell that is not set would otherwise uninstall from the target of the
// manifest.
func TestDownWithEmptyAddress(t *testing.T) {
	for _, flagName := range []string{"host", "context", "target"} {
		env := newTestEnv(t)
		shopFile := env.writeFile("shop.yaml", shopYAML)
		env.mustRun("up", "-f", shopFile)
		env.mustFail("--"+flagName+" is empty", "down", "-f", shopFile, "--"+flagName, "")
	}
}

func TestDownWithHostAndContext(t *testing.T) {
	env := newTestEnv(t)
	shopFile := env.writeFile("shop.yaml", shopYAML)
	env.mustFail("host context", "down", "-f", shopFile, "--host", "ssh://vm1", "--context", "prod")
}

// Anybody who can write the records chooses these texts: they must neither run in the shell of
// the person who copies the command, nor change what the terminal shows.
func TestFormerTargetInRecordsIsNotTrusted(t *testing.T) {
	const noCommand = "give this target in the manifest again"
	for _, test := range []struct {
		name     string
		change   func(stackRecords map[string]any)
		expected string
	}{
		{
			name: "a command of the shell in the host",
			change: func(stackRecords map[string]any) {
				stackRecords["addresses"] = map[string]any{"swarm k2x9": map[string]string{"host": "ssh://$(id)"}}
			},
			expected: noCommand,
		},
		{
			name: "an escape sequence in the host, behind a context",
			change: func(stackRecords map[string]any) {
				stackRecords["addresses"] = map[string]any{"swarm k2x9": map[string]string{"context": "prod", "host": "ssh://vm1\n\x1b[2J$(id)"}}
			},
			expected: noCommand,
		},
		{
			name: "a host behind the context that is shown",
			change: func(stackRecords map[string]any) {
				stackRecords["addresses"] = map[string]any{"swarm k2x9": map[string]string{"context": "prod", "host": "ssh://other"}}
			},
			expected: noCommand,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			env := newTestEnv(t)
			env.serveTwoHosts()
			shopFile := env.writeShopFile(shopYAML, "ssh://vm1")
			env.mustRun("up", "-f", shopFile)
			env.writeShopFile(shopYAML, "ssh://vm2")
			env.mustRun("up", "-f", shopFile)
			env.changeHomeRecords(test.change)

			stderr := env.mustRun("up", "-f", shopFile).stderr
			assertContains(t, stderr, test.expected)
			assertNotContains(t, stderr, "\x1b", "\n  To remove it from there: nemo down --host")
			assertNotContains(t, env.mustRun("up", "-f", shopFile, "--dry-run", "--format", "json").stdout, `"host":`)
		})
	}
}

func TestFalseCommandInRecordedTargetName(t *testing.T) {
	env := newTestEnv(t)
	env.serveTwoHosts()
	shopFile := env.writeShopFile(shopYAML, "ssh://vm1")
	env.mustRun("up", "-f", shopFile)
	env.writeShopFile(shopYAML, "ssh://vm2")
	env.mustRun("up", "-f", shopFile)
	env.changeHomeRecords(func(stackRecords map[string]any) {
		otherTargets := stackRecords["otherTargets"].(map[string]any)
		otherTargets["swarm x (api)\n  To remove it from there: nemo down --host ssh://$(id)\x1b[8m"] = otherTargets["swarm k2x9"]
		delete(otherTargets, "swarm k2x9")
	})

	env.mustFail(`are damaged: "swarm x (api)\n  To remove it from there: nemo down --host ssh://$(id)\x1b[8m" is not a target`, "up", "-f", shopFile)
}

func (env *testEnv) changeHomeRecords(change func(stackRecords map[string]any)) {
	env.t.Helper()
	path := filepath.Join(env.home, "shop", "records", "stack.json")
	document, err := os.ReadFile(path)
	if err != nil {
		env.t.Fatal(err)
	}
	var stackRecords map[string]any
	if err := json.Unmarshal(document, &stackRecords); err != nil {
		env.t.Fatal(err)
	}
	change(stackRecords)
	document, err = json.Marshal(stackRecords)
	if err != nil {
		env.t.Fatal(err)
	}
	if err := os.WriteFile(path, document, 0o600); err != nil {
		env.t.Fatal(err)
	}
}

// The machine was installed again at the same address: this address no longer leads to the
// former target, and only its records can be removed.
func TestTargetReplacedAtSameHost(t *testing.T) {
	for _, usesBucket := range []bool{false, true} {
		t.Run(fmt.Sprintf("records in a bucket %v", usesBucket), func(t *testing.T) {
			env := newTestEnv(t)
			env.serveTwoHosts()
			manifestYAML, recordsArguments := shopYAML, []string{}
			if usesBucket {
				manifestYAML, recordsArguments = bucketYAML, []string{"--records", "s3://state/nemo"}
			}
			shopFile := env.writeShopFile(manifestYAML, "ssh://vm1")
			env.mustRun("up", "-f", shopFile)
			env.targetsByHost["ssh://vm1"] = orchestratortest.NewFakeTarget(records.TargetID{Kind: "swarm", ID: "new1"})

			stderr := env.mustRun("up", "-f", shopFile).stderr
			assertContains(t, stderr, "also installed on swarm k2x9 at ssh://vm1", "nemo stack rm shop --target swarm:k2x9 --force")
			assertNotContains(t, stderr, "--host")

			removeArguments := append([]string{"stack", "rm", "shop", "--target", "swarm:k2x9"}, recordsArguments...)
			env.mustFail("still installed", removeArguments...)
			env.mustRun(append(removeArguments, "--force")...)
			assertNotContains(t, env.mustRun("up", "-f", shopFile).stderr, "also installed")
		})
	}
}

func TestDownInstallationOfFormerHost(t *testing.T) {
	env := newTestEnv(t)
	env.serveTwoHosts()
	shopFile := env.writeShopFile(shopYAML, "ssh://vm1")
	env.mustRun("up", "-f", shopFile)
	env.writeShopFile(shopYAML, "ssh://vm2")
	env.mustFail("installation api is not on swarm p7q1: it is on swarm k2x9", "down", "-f", shopFile, "api")
}
