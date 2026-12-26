package main

import (
	"errors"
	"strings"
	"testing"

	"github.com/sntns/nemo/next/pkg/orchestrator/orchestratortest"
	"github.com/sntns/nemo/next/pkg/records"
)

// The records of a stack may be in two places: the home still has those of the targets
// where no command ran since the manifest gives another place.
func TestStackRemoveRecordsInTwoLocations(t *testing.T) {
	tests := []struct {
		name string
		// isFirstTargetMoved is true if an up has moved the records of the first target.
		isFirstTargetMoved bool
	}{
		{name: "all in the home", isFirstTargetMoved: false},
		{name: "one target in each place", isFirstTargetMoved: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// Given a stack on two targets, whose manifest then gives a bucket
			env := newTestEnv(t)
			env.mustRun("stack", "import", env.writeFile("shop.yaml", shopYAML))
			env.mustRun("up")
			firstTarget := env.target
			env.target = orchestratortest.NewFakeTarget(records.TargetID{Kind: "swarm", ID: "p7q1"})
			env.mustRun("up")
			env.mustRun("stack", "import", env.writeFile("shop.yaml", bucketYAML))
			env.target = firstTarget
			if tc.isFirstTargetMoved {
				env.mustRun("up")
			}

			// When it is removed, nothing is, because the stack is installed
			env.mustFail("stack shop is still installed", "stack", "rm", "shop")
			assertContains(t, env.mustRun("stack", "ls").stdout, "swarm:p7q1", "saved (current)")

			// When it is removed with --force, no records are left
			env.mustRun("stack", "rm", "shop", "--force")
			assertNotContains(t, env.mustRun("stack", "ls").stdout, "shop")
			if env.hasHomeRecords() || env.hasBucketRecords("nemo") {
				t.Errorf("expected no records, got records in the home: %v, in the bucket: %v", env.hasHomeRecords(), env.hasBucketRecords("nemo"))
			}
		})
	}
}

// The bucket has only the history of its target, and the home has a target where the
// stack is installed: the refusal comes before anything is removed.
func TestStackRemoveRefusedKeepsBothLocations(t *testing.T) {
	env := newTestEnv(t)
	env.mustRun("stack", "import", env.writeFile("shop.yaml", shopYAML))
	env.mustRun("up")
	firstTarget := env.target
	env.target = orchestratortest.NewFakeTarget(records.TargetID{Kind: "swarm", ID: "p7q1"})
	env.mustRun("up")
	env.mustRun("stack", "import", env.writeFile("shop.yaml", bucketYAML))
	env.target = firstTarget
	env.mustRun("down")

	env.mustFail("stack shop is still installed", "stack", "rm", "shop")
	if !env.hasHomeRecords() || !env.hasBucketRecords("nemo") {
		t.Errorf("expected the records of both places, got records in the home: %v, in the bucket: %v", env.hasHomeRecords(), env.hasBucketRecords("nemo"))
	}
}

// --target finds its target in both places, and the target may be gone.
func TestStackRemoveTargetInTwoLocations(t *testing.T) {
	env := newTestEnv(t)
	env.mustRun("stack", "import", env.writeFile("shop.yaml", shopYAML))
	env.mustRun("up")
	firstTarget := env.target
	env.target = orchestratortest.NewFakeTarget(records.TargetID{Kind: "swarm", ID: "k7q1"})
	env.mustRun("up")
	env.mustRun("stack", "import", env.writeFile("shop.yaml", bucketYAML))
	env.target = firstTarget
	env.mustRun("up")
	env.targetError = errors.New("cannot connect to the Docker daemon")

	// swarm:k is the start of the name of a target in each place.
	env.mustFail("swarm:k is the start of the names of 2 targets of stack shop: its targets are swarm k2x9 and swarm k7q1", "stack", "rm", "shop", "--target", "swarm:k", "--force")
	env.mustRun("stack", "rm", "shop", "--target", "swarm:k7q1", "--force")
	if env.hasHomeRecords() || !env.hasBucketRecords("nemo") {
		t.Errorf("expected only the records of the bucket, got records in the home: %v, in the bucket: %v", env.hasHomeRecords(), env.hasBucketRecords("nemo"))
	}
	env.mustRun("stack", "rm", "shop", "--target", "swarm:k2x9", "--force")
	if env.hasBucketRecords("nemo") {
		t.Error("expected no records in the bucket")
	}
	assertContains(t, env.mustRun("stack", "inspect").stdout, "name: shop")
}

func TestStackRemoveTargetWithoutRecords(t *testing.T) {
	env := newTestEnv(t)
	env.mustRun("stack", "import", env.writeFile("shop.yaml", shopYAML))
	env.mustFail("stack shop has no target named swarm:zzz", "stack", "rm", "shop", "--target", "swarm:zzz")
	assertContains(t, env.mustRun("stack", "inspect").stdout, "name: shop")
	// Without --target, the manifest is all there is to remove.
	env.mustRun("stack", "rm", "shop")
	if stdout := env.mustRun("stack", "ls").stdout; strings.Contains(stdout, "shop") {
		t.Errorf("expected no stack, got:\n%s", stdout)
	}
}
