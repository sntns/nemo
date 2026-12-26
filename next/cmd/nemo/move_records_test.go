package main

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/orchestrator/orchestratortest"
	"github.com/sntns/nemo/next/pkg/records"
)

const bucketYAML = shopYAML + "records: s3://state/nemo\n"

// hasHomeRecords reports whether the home holds records of shop.
func (env *testEnv) hasHomeRecords() bool {
	_, err := os.Stat(filepath.Join(env.home, "shop", "records", "stack.json"))
	return err == nil
}

// hasBucketRecords reports whether the bucket holds records of shop under a
// prefix.
func (env *testEnv) hasBucketRecords(prefix string) bool {
	env.t.Helper()
	_, err := env.bucket.GetObject(env.t.Context(), prefix+"/shop/stack.json")
	if err != nil && !errors.Is(err, errdefs.ErrNotFound) {
		env.t.Fatal(err)
	}
	return err == nil
}

func hasInstallAction(actions []string) bool {
	return slices.ContainsFunc(actions, func(action string) bool { return strings.HasPrefix(action, "install ") })
}

func TestRecordsMoveToManifestLocation(t *testing.T) {
	env := newTestEnv(t)
	shopFile := env.writeFile("shop.yaml", shopYAML)
	env.mustRun("up", "-f", shopFile)
	env.writeFile("shop.yaml", bucketYAML)
	homeRecords := filepath.Join(env.home, "shop", "records")

	// The commands that only read leave the records where they are.
	assertContains(t, env.mustRun("status", "-f", shopFile).stdout, "install succeeded")
	assertContains(t, env.mustRun("installation", "runs", "web", "-f", shopFile).stdout, "install")
	dryRun := env.mustRun("up", "-f", shopFile, "--dry-run")
	assertNotContains(t, dryRun.stdout, "install ")
	assertContains(t, dryRun.stderr, "warning: shop: the records are still in "+homeRecords+": the next nemo up or nemo down will move them to the location in the manifest")
	if !env.hasHomeRecords() || env.hasBucketRecords("nemo") {
		t.Fatal("expected the records still in the home only")
	}

	// The up moves them, and does not install the stack again.
	actionCount := len(env.modifyingActions())
	up := env.mustRun("up", "-f", shopFile)
	assertContains(t, up.stderr, "shop: moving records: from "+homeRecords+" to s3://state/nemo/shop")
	if actions := env.modifyingActions()[actionCount:]; hasInstallAction(actions) || len(actions) != 3 {
		t.Errorf("expected three actions and no install, got %v", actions)
	}
	if env.hasHomeRecords() || !env.hasBucketRecords("nemo") {
		t.Error("expected the records moved to the bucket")
	}
	assertNotContains(t, env.mustRun("up", "-f", shopFile).stderr, "moving")
	assertContains(t, env.mustRun("status", "-f", shopFile).stdout, "upgrade succeeded")
	env.mustRun("down", "-f", shopFile)
}

func TestRecordsMoveOnModifyingCommands(t *testing.T) {
	for name, args := range map[string][]string{
		"down":      {"down"},
		"uninstall": {"installation", "uninstall", "web"},
		"upgrade":   {"installation", "upgrade", "web"},
		"install":   {"installation", "install", "addon", "--bundle"},
	} {
		t.Run(name, func(t *testing.T) {
			env := newTestEnv(t)
			env.mustRun("stack", "import", env.writeFile("shop.yaml", shopYAML))
			env.mustRun("up")
			env.mustRun("stack", "import", env.writeFile("shop.yaml", bucketYAML))
			// The address of the addon depends on the test folder.
			if name == "install" {
				args = append(args, env.addonAddress())
			}
			assertContains(t, env.mustRun(args...).stderr, "moving records")
			if env.hasHomeRecords() || !env.hasBucketRecords("nemo") {
				t.Error("expected the records moved to the bucket")
			}
		})
	}
}

func TestRecordsMoveResumeAfterKill(t *testing.T) {
	env := newTestEnv(t)
	shopFile := env.writeFile("shop.yaml", shopYAML)
	env.mustRun("up", "-f", shopFile)

	// The records were copied to the bucket, and are still in the home.
	document, err := os.ReadFile(filepath.Join(env.home, "shop", "records", "stack.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := env.bucket.PutObject(t.Context(), "nemo/shop/stack.json", document); err != nil {
		t.Fatal(err)
	}
	env.writeFile("shop.yaml", bucketYAML)
	env.mustRun("up", "-f", shopFile)
	if env.hasHomeRecords() {
		t.Error("expected the records of the home removed")
	}
	env.mustRun("up", "-f", shopFile)
}

func TestRecordsMoveFailure(t *testing.T) {
	env := newTestEnv(t)
	shopFile := env.writeFile("shop.yaml", shopYAML)
	env.mustRun("up", "-f", shopFile)
	env.writeFile("shop.yaml", bucketYAML)
	env.bucket.FailCall = func(call, key string) (bool, error) {
		if call == "Put" && strings.HasSuffix(key, "stack.json") {
			return false, errors.New("access denied")
		}
		return false, nil
	}

	actionCount := len(env.modifyingActions())
	env.mustFail("access denied", "up", "-f", shopFile)
	if actions := env.modifyingActions()[actionCount:]; len(actions) > 0 || !env.hasHomeRecords() {
		t.Errorf("expected no action and the records in the home, got actions %v, records in the home: %v", actions, env.hasHomeRecords())
	}

	env.bucket.FailCall = nil
	env.mustRun("up", "-f", shopFile)
}

// Only the user knows which of the two records are right.
func TestRecordsInTwoLocations(t *testing.T) {
	env := newTestEnv(t)
	shopFile := env.writeFile("shop.yaml", bucketYAML)
	env.mustRun("up", "-f", shopFile)
	env.writeFile("shop.yaml", shopYAML)
	env.mustRun("up", "-f", shopFile)
	env.writeFile("shop.yaml", bucketYAML)

	actionCount := len(env.modifyingActions())
	for _, verb := range [][]string{
		{"up"},
		{"up", "--dry-run"},
		{"down"},
		{"status"},
	} {
		t.Run(strings.Join(verb, " "), func(t *testing.T) {
			args := append(verb, "-f", shopFile)
			result := env.runCommand(args...)
			assertFailed(t, args, result, "stack shop has different records in two locations")
			assertContains(t, result.stderr, "s3://state/nemo/shop", filepath.Join(env.home, "shop", "records"))
		})
	}
	if actions := env.modifyingActions()[actionCount:]; len(actions) > 0 {
		t.Errorf("expected no action, got %v", actions)
	}
}

func TestRecordsMoveIgnoresUninstalledStack(t *testing.T) {
	env := newTestEnv(t)
	shopFile := env.writeFile("shop.yaml", bucketYAML)
	env.mustRun("up", "-f", shopFile)
	homeFile := env.writeFile("other.yaml", shopYAML)
	env.mustRun("up", "-f", homeFile)
	env.mustRun("down", "-f", homeFile)
	// The records left in the home have nothing installed: they block nothing.
	env.mustRun("up", "-f", shopFile)
}

// Two stacks may have the same name on two targets: their records stay apart.
func TestRecordsMoveSameStackOnAnotherTarget(t *testing.T) {
	env := newTestEnv(t)
	laptop := env.target
	production := orchestratortest.NewFakeTarget(records.TargetID{Kind: "swarm", ID: "p7q1"})
	shopFile := env.writeFile("shop.yaml", shopYAML)
	prodFile := env.writeFile("prod.yaml", bucketYAML)
	env.mustRun("up", "-f", shopFile)
	env.serveHealthyShop()

	env.target = production
	env.serveHealthyShop()
	for range 2 {
		actionCount := len(env.modifyingActions())
		assertNotContains(t, env.mustRun("up", "-f", prodFile).stderr, "moving")
		actions := env.modifyingActions()[actionCount:]
		if len(actions) != 3 || !env.hasHomeRecords() || !env.hasBucketRecords("nemo") {
			t.Fatalf("expected three actions and records in both places, got %v, in the home: %v", actions, env.hasHomeRecords())
		}
		assertContains(t, env.mustRun("status", "-f", prodFile).stdout, "shop is ready")
	}

	env.target = laptop
	assertContains(t, env.mustRun("status", "-f", shopFile).stdout, "shop is ready")
}

func TestRecordsMoveTwoTargets(t *testing.T) {
	env := newTestEnv(t)
	shopFile := env.writeFile("shop.yaml", shopYAML)
	targets := []*orchestratortest.FakeTarget{
		env.target,
		orchestratortest.NewFakeTarget(records.TargetID{Kind: "swarm", ID: "p7q1"}),
	}
	for _, fakeTarget := range targets {
		env.target = fakeTarget
		env.mustRun("up", "-f", shopFile)
	}

	// The records of each target move with the first command on it.
	env.writeFile("shop.yaml", bucketYAML)
	for i, fakeTarget := range targets {
		env.target = fakeTarget
		actionCount := len(env.modifyingActions())
		assertContains(t, env.mustRun("up", "-f", shopFile).stderr, "shop: moving records: from ")
		if actions := env.modifyingActions()[actionCount:]; hasInstallAction(actions) {
			t.Errorf("expected no install, got %v", actions)
		}
		// The home keeps records until the second target has moved.
		if inHome := env.hasHomeRecords(); inHome != (i == 0) || !env.hasBucketRecords("nemo") {
			t.Errorf("after the up on target %d, expected records in the home: %v, got %v", i+1, i == 0, inHome)
		}
	}
	for _, fakeTarget := range targets {
		env.target = fakeTarget
		env.serveHealthyShop()
		assertContains(t, env.mustRun("status", "-f", shopFile).stdout, "shop is ready")
		env.mustRun("down", "-f", shopFile)
	}
}

func TestInstallationUninstallPerTarget(t *testing.T) {
	env := newTestEnv(t)
	shopFile := env.writeFile("shop.yaml", shopYAML)
	first := env.target
	second := orchestratortest.NewFakeTarget(records.TargetID{Kind: "swarm", ID: "p7q1"})
	for _, fakeTarget := range []*orchestratortest.FakeTarget{first, second} {
		env.target = fakeTarget
		env.mustRun("up", "-f", shopFile)
	}
	for _, fakeTarget := range []*orchestratortest.FakeTarget{second, first} {
		env.target = fakeTarget
		actionCount := len(env.modifyingActions())
		env.mustRun("installation", "uninstall", "web", "-f", shopFile)
		if actions := env.modifyingActions()[actionCount:]; !slices.Equal(actions, []string{"uninstall web"}) {
			t.Errorf("expected only the uninstall of web, got %v", actions)
		}
	}
}

func TestStackImportMovesRecords(t *testing.T) {
	env := newTestEnv(t)
	env.mustRun("stack", "import", env.writeFile("shop.yaml", bucketYAML))
	env.mustRun("up")

	// The new manifest names another location than the stored one.
	teamYAML := strings.Replace(bucketYAML, "state/nemo", "state/team", 1)
	imported := env.mustRun("stack", "import", env.writeFile("shop.yaml", teamYAML))
	assertContains(t, imported.stderr, "moving records: from s3://state/nemo/shop to s3://state/team/shop")
	// Others may still use the first location: the records are copied.
	if !env.hasBucketRecords("nemo") || !env.hasBucketRecords("team") {
		t.Error("expected the records in both locations")
	}

	actionCount := len(env.modifyingActions())
	env.mustRun("up")
	if actions := env.modifyingActions()[actionCount:]; slices.Contains(actions, "install web") {
		t.Errorf("expected no install of web, got %v", actions)
	}
	env.mustFail("stack shop has different records in two locations", "stack", "import", env.writeFile("shop.yaml", bucketYAML))
	assertContains(t, env.mustRun("stack", "inspect").stdout, "s3://state/team")
}
