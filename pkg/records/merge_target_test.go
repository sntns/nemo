package records_test

import (
	"encoding/json"
	"math/rand/v2"
	"reflect"
	"testing"

	"github.com/sntns/nemo/pkg/records"
	"github.com/sntns/nemo/pkg/target"
)

// The stack that is merged is on two targets. Nothing is installed on the other one
// any more, but its history and a run that is not finished are there.
func TestMergeTargetWithOtherTargets(t *testing.T) {
	swarmA := records.TargetID{Kind: "swarm", ID: "a"}
	swarmB := records.TargetID{Kind: "swarm", ID: "b"}
	newMergedStack := func() *records.StackRecords {
		stackRecords := &records.StackRecords{
			Installations: map[string]*records.Installation{
				"api": {
					PendingRun: &records.PendingRun{
						ID:     "01",
						Action: records.ActionInstall,
						Target: swarmB,
						Bundle: records.BundleRef{Digest: "sha256:b"},
					},
				},
			},
			LastOperation: records.Operation{Name: "up", User: "bob"},
			Bundles:       map[string]json.RawMessage{"sha256:b": []byte(`{}`)},
		}
		stackRecords.SelectTarget(swarmA)
		stackRecords.Installations["api"] = newInstallation(swarmA, "1")
		stackRecords.LastOperation = records.Operation{Name: "up", User: "ana"}
		return stackRecords
	}

	t.Run("into records without them", func(t *testing.T) {
		stackRecords := &records.StackRecords{}
		hasChange, isMerged := stackRecords.MergeTarget(newMergedStack(), records.TargetID{})
		if !hasChange || !isMerged {
			t.Fatalf("expected a change that is merged, got %v and %v", hasChange, isMerged)
		}
		if !reflect.DeepEqual(stackRecords, newMergedStack()) {
			t.Errorf("expected %+v, got %+v", newMergedStack(), stackRecords)
		}
	})

	t.Run("into the same records", func(t *testing.T) {
		stackRecords := newMergedStack()
		hasChange, isMerged := stackRecords.MergeTarget(newMergedStack(), records.TargetID{})
		if hasChange || !isMerged {
			t.Fatalf("expected no change and a merge, got %v and %v", hasChange, isMerged)
		}
		if !reflect.DeepEqual(stackRecords, newMergedStack()) {
			t.Errorf("expected the records unchanged, got %+v", stackRecords)
		}
	})

	t.Run("into different records of the other target", func(t *testing.T) {
		newStackRecords := func() *records.StackRecords {
			return &records.StackRecords{
				Installations: map[string]*records.Installation{"api": newInstallation(swarmB, "2")},
			}
		}
		stackRecords := newStackRecords()
		hasChange, isMerged := stackRecords.MergeTarget(newMergedStack(), records.TargetID{})
		if hasChange || isMerged {
			t.Fatalf("expected no change and no merge, got %v and %v", hasChange, isMerged)
		}
		if !reflect.DeepEqual(stackRecords, newStackRecords()) {
			t.Errorf("expected the records unchanged, got %+v", stackRecords)
		}
	})
}

// A stack on random targets is merged into empty records, whole and one target after
// the other. Each target must have the same installations as in the first stack.
func TestMergeTargetRandomStacks(t *testing.T) {
	targetIDs := []records.TargetID{
		{Kind: "swarm", ID: "a"},
		{Kind: "swarm", ID: "b"},
		{Kind: "compose", ID: "a"},
	}
	random := rand.New(rand.NewPCG(1, 2))

	for range 1000 {
		original := &records.StackRecords{}
		for step := range random.IntN(8) {
			targetID := targetIDs[random.IntN(len(targetIDs))]
			original.SelectTarget(targetID)
			installation := newInstallation(targetID, string(rune('a'+step)))
			if random.IntN(3) == 0 {
				installation.LastAppliedRun.Action = records.ActionUninstall
			}
			original.Installations[[]string{"api", "database"}[random.IntN(2)]] = installation
			if random.IntN(4) == 0 {
				original.Installations["bucket"] = newInstallation(records.TargetID{}, "1")
			}
			original.LastOperation = records.Operation{Name: "up", User: targetID.String()}
			if original.Addresses == nil {
				original.Addresses = map[string]target.Address{}
			}
			original.Addresses[targetID.String()] = target.Address{Context: targetID.String()}
		}

		wholeStack := &records.StackRecords{}
		_, isMerged := wholeStack.MergeTarget(original, records.TargetID{})
		if !isMerged {
			t.Fatalf("expected %+v to be merged", original)
		}
		stackByTarget := &records.StackRecords{}
		for _, targetID := range original.ListTargets() {
			targetStack, _ := original.SplitTarget(targetID)
			if targetID.IsZero() || targetStack == nil {
				continue
			}
			if len(targetStack.Addresses) != 1 {
				t.Fatalf("expected only the address of %s, got %v", targetID, targetStack.Addresses)
			}
			_, isMerged := stackByTarget.MergeTarget(targetStack, targetID)
			if !isMerged {
				t.Fatalf("expected the records of %s to be merged", targetID)
			}
		}

		for _, targetID := range targetIDs {
			expectedStack := original.Clone()
			expectedStack.SelectTarget(targetID)
			for name, mergedStack := range map[string]*records.StackRecords{"whole": wholeStack, "by target": stackByTarget} {
				mergedStack.SelectTarget(targetID)
				if len(expectedStack.Installations) == 0 && len(mergedStack.Installations) == 0 {
					continue
				}
				if !reflect.DeepEqual(mergedStack.Installations, expectedStack.Installations) {
					t.Fatalf("%s: expected %+v on %s, got %+v", name, expectedStack.Installations, targetID, mergedStack.Installations)
				}
				if mergedStack.Addresses[targetID.String()] != original.Addresses[targetID.String()] {
					t.Fatalf("%s: expected the address of %s, got %v", name, targetID, mergedStack.Addresses)
				}
			}
		}
	}
}
