package records_test

import (
	"encoding/json"
	"maps"
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"

	"github.com/sntns/nemo/next/pkg/records"
)

func newInstallation(targetID records.TargetID, version string) *records.Installation {
	return &records.Installation{
		Installed: true,
		LastAppliedRun: records.Run{
			ID:      version,
			Action:  records.ActionInstall,
			Version: version,
			Target:  targetID,
			Status:  records.Succeeded,
		},
		Bundle: records.BundleRef{Version: version},
	}
}

// Random ups on three targets, compared with a model: a map of versions for each
// target, and one for the installations that are on no target.
func TestSelectTargetRandomSequence(t *testing.T) {
	targetIDs := []records.TargetID{
		{Kind: "swarm", ID: "a"},
		{Kind: "swarm", ID: "b"},
		{Kind: "compose", ID: "a"},
	}
	installationNames := []string{"api", "database", "bucket"}
	random := rand.New(rand.NewPCG(1, 2))

	for range 3000 {
		stackRecords := &records.StackRecords{}
		versionsByTarget := map[records.TargetID]map[string]string{}
		for _, targetID := range targetIDs {
			versionsByTarget[targetID] = map[string]string{}
		}
		versionsOnNoTarget := map[string]string{}

		for step := range 12 {
			targetID := targetIDs[random.IntN(len(targetIDs))]
			stackRecords.SelectTarget(targetID)

			expectedVersions := maps.Clone(versionsOnNoTarget)
			maps.Copy(expectedVersions, versionsByTarget[targetID])
			if versions := stackRecords.ListPresentVersions(); !reflect.DeepEqual(versions, expectedVersions) {
				t.Fatalf("%s: expected %v, got %v", targetID, expectedVersions, versions)
			}
			if len(versionsByTarget[targetID]) > 0 && stackRecords.LastOperation.User != targetID.String() {
				t.Fatalf("%s: expected its own last operation, got that of %q", targetID, stackRecords.LastOperation.User)
			}

			installationName := installationNames[random.IntN(len(installationNames))]
			version := string(rune('a' + step))
			_, isOnNoTarget := versionsOnNoTarget[installationName]
			isOnTarget := false
			for _, versions := range versionsByTarget {
				if _, ok := versions[installationName]; ok {
					isOnTarget = true
				}
			}
			// Two ups out of three install on the target, the third on no target. An
			// installation is never on both.
			installsOnTarget := random.IntN(3) < 2
			if installsOnTarget && !isOnNoTarget {
				stackRecords.Installations[installationName] = newInstallation(targetID, version)
				versionsByTarget[targetID][installationName] = version
			}
			if !installsOnTarget && !isOnTarget {
				stackRecords.Installations[installationName] = newInstallation(records.TargetID{}, version)
				versionsOnNoTarget[installationName] = version
			}
			stackRecords.LastOperation = records.Operation{Name: "up", User: targetID.String()}

			document, err := stackRecords.Encode()
			if err != nil {
				t.Fatal(err)
			}
			var decodedRecords records.StackRecords
			if err := json.Unmarshal(document, &decodedRecords); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(decodedRecords.Clone().ListTargets(), stackRecords.ListTargets()) {
				t.Fatalf("expected the targets %v once decoded, got %v", stackRecords.ListTargets(), decodedRecords.ListTargets())
			}
			stackRecords = &decodedRecords
		}
	}
}

func TestListAndRemoveTargets(t *testing.T) {
	swarmA := records.TargetID{Kind: "swarm", ID: "a"}
	swarmB := records.TargetID{Kind: "swarm", ID: "b"}
	noTarget := records.TargetID{}
	uninstalledWeb := newInstallation(swarmA, "1")
	uninstalledWeb.LastAppliedRun.Action = records.ActionUninstall
	uninstalledWeb.Installed = false
	stackRecords := &records.StackRecords{
		Installations: map[string]*records.Installation{
			"api":    newInstallation(swarmA, "1"),
			"web":    uninstalledWeb,
			"bucket": newInstallation(noTarget, "1"),
		},
	}

	stackRecords.SelectTarget(swarmB)
	expectedInstallations := map[string][]string{"swarm a": {"api"}}
	if installations := stackRecords.ListInstallationsByOtherTarget(); !reflect.DeepEqual(installations, expectedInstallations) {
		t.Errorf("expected %v on the other targets, got %v", expectedInstallations, installations)
	}
	if targetIDs := stackRecords.ListTargets(); !slices.Equal(targetIDs, []records.TargetID{swarmA, noTarget}) {
		t.Errorf("expected swarm a then no target, got %v", targetIDs)
	}

	stackRecords.RemoveTarget(swarmA)
	if targetIDs := stackRecords.ListTargets(); !slices.Equal(targetIDs, []records.TargetID{noTarget}) {
		t.Errorf("expected no target after RemoveTarget, got %v", targetIDs)
	}
	if installations := stackRecords.ListInstallationsByOtherTarget(); len(installations) > 0 {
		t.Errorf("expected nothing on the other targets after RemoveTarget, got %v", installations)
	}
}
