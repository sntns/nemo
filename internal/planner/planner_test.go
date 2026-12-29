package planner_test

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/sntns/nemo/internal/planner"
	"github.com/sntns/nemo/pkg/errdefs"
	"github.com/sntns/nemo/pkg/plan"
	"github.com/sntns/nemo/pkg/plan/plantest"
	"github.com/sntns/nemo/pkg/records"
	"github.com/sntns/nemo/pkg/status"
	"github.com/sntns/nemo/pkg/target"
)

var (
	thisTarget  = records.TargetID{Kind: "swarm", ID: "k2x9"}
	otherTarget = records.TargetID{Kind: "swarm", ID: "p7q1"}
)

type planTestCase struct {
	name        string
	changeInput func(input *planner.Input)
	// expectedNodes are lines of plantest.FormatNodes.
	expectedNodes   []string
	expectedWarning string
	// expectedError is a part of the error, and expectedRemedy the remedy of its first
	// diagnostic.
	expectedError  string
	expectedKind   error
	expectedRemedy errdefs.Remedy
}

func checkPlan(t *testing.T, test planTestCase, madePlan *plan.Plan, err error) {
	t.Helper()
	if test.expectedError != "" {
		if err == nil || !strings.Contains(err.Error(), test.expectedError) {
			t.Fatalf("expected error %q, got %v", test.expectedError, err)
		}
		if !errors.Is(err, test.expectedKind) {
			t.Fatalf("expected error kind %v, got %v", test.expectedKind, err)
		}
		remedy := errdefs.AsDiagnostics(err)[0].Remedy
		if test.expectedRemedy.Code != "" && !reflect.DeepEqual(remedy, test.expectedRemedy) {
			t.Fatalf("expected remedy %v, got %v", test.expectedRemedy, remedy)
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}

	nodes := plantest.FormatNodes(madePlan)
	if !slices.Equal(nodes, test.expectedNodes) {
		t.Fatalf("expected nodes:\n%s\ngot:\n%s", strings.Join(test.expectedNodes, "\n"), strings.Join(nodes, "\n"))
	}
	hasExpectedWarning := slices.ContainsFunc(madePlan.Warnings, func(warning errdefs.Diagnostic) bool {
		return warning.Error() == test.expectedWarning
	})
	if test.expectedWarning != "" && !hasExpectedWarning {
		t.Fatalf("expected warning %q, got %v", test.expectedWarning, madePlan.Warnings)
	}
	if test.expectedWarning == "" && len(madePlan.Warnings) > 0 {
		t.Errorf("expected no warning, got %v", madePlan.Warnings)
	}
}

// newDigest returns a digest made of one character.
func newDigest(character byte) string {
	return "sha256:" + strings.Repeat(string(character), 64)
}

func newBundleRef(repository, version string, digestCharacter byte) plan.BundleRef {
	return plan.BundleRef{
		Address:    "docker://" + repository + ":" + version,
		Repository: repository,
		Version:    version,
		Digest:     newDigest(digestCharacter),
	}
}

func newSecretInput(digest string) records.InputValue {
	return records.InputValue{Digest: digest}
}

// newRecordedInstallation returns an installation whose last run, an upgrade,
// succeeded on this target.
func newRecordedInstallation(bundle plan.BundleRef, parameters map[string]records.InputValue, dependencies map[string]string) *records.Installation {
	lastRun := records.Run{
		ID:     "01JFX",
		Action: "upgrade",
		Status: records.Succeeded,
		Target: thisTarget,
	}
	return &records.Installation{
		Bundle: records.BundleRef{
			Address:         bundle.Address,
			Repository:      bundle.Repository,
			Version:         bundle.Version,
			Digest:          bundle.Digest,
			HasStatusAction: true,
		},
		Runs:           []records.Run{lastRun},
		LastAppliedRun: lastRun,
		Installed:      true,
		Inputs:         records.Inputs{Parameters: parameters},
		Dependencies:   dependencies,
	}
}

// newShopInput returns the input of an up of a stack that has two installations,
// database and api. api depends on database, whose output is its parameter db-url.
// Nothing changed since their last runs.
func newShopInput(policy plan.Policy) planner.Input {
	database := newBundleRef("registry.example.com/shop/database", "16.2.0", 'd')
	api := newBundleRef("registry.example.com/shop/api", "1.4.0", 'a')
	return planner.Input{
		Stack:        "shop",
		ManifestName: "shop.yaml",
		Request: plan.Request{
			Direction: plan.DirectionUp,
			Policy:    policy,
		},
		Target: thisTarget,
		InstallerSupport: planner.InstallerSupport{
			Docker:      true,
			BuiltByNemo: true,
		},
		Desired: []planner.DesiredInstallation{
			{
				Name:          "database",
				IsBuiltByNemo: true,
				Bundle:        database,
				ServiceNames:  []string{"database"},
			},
			{
				Name:          "api",
				IsBuiltByNemo: true,
				Bundle:        api,
				Parameters: map[string]records.InputValue{
					"log-level": records.NewPlainInput("info"),
					"db-url":    records.NewPlainInput("postgres://db"),
				},
				Dependencies:      map[string]string{"db": "database"},
				DependencySources: map[string]string{"db-url": "database"},
				ServiceNames:      []string{"api"},
			},
		},
		Records: &records.StackRecords{
			Name:   "shop",
			Serial: 43,
			Installations: map[string]*records.Installation{
				"database": newRecordedInstallation(database, nil, nil),
				"api": newRecordedInstallation(
					api,
					map[string]records.InputValue{
						"log-level": records.NewPlainInput("info"),
						"db-url":    records.NewPlainInput("postgres://db"),
					},
					map[string]string{"db": "database"},
				),
			},
		},
		Uninstalls: map[string]planner.UninstallInput{
			"database": {},
			"api":      {},
		},
		Statuses: map[string]status.Result{},
	}
}

// addNetwork puts database and api on the network of the stack, id-1 on the target,
// as their last runs did.
func addNetwork(input *planner.Input) *planner.Network {
	const nodeID = "network:shop_default"
	input.Networks = []planner.Network{
		{
			Network:    target.Network{Name: "shop_default", Hash: "sha256:4e"},
			DeclaredBy: []string{"api", "database"},
			Inspection: target.NetworkInspection{
				Exists:       true,
				OwnedByStack: true,
				ID:           "id-1",
				Network:      target.Network{Hash: "sha256:4e"},
			},
			UsedBy: []string{"api", "database"},
		},
	}
	for i, desiredInstallation := range input.Desired {
		input.Desired[i].ObjectIDs = map[string]string{nodeID: "id-1"}
		input.Records.Installations[desiredInstallation.Name].Inputs.ObjectIDs = map[string]string{nodeID: "id-1"}
	}
	return &input.Networks[0]
}

// addChangedNetwork adds the network of the stack, whose declaration changed.
func addChangedNetwork(input *planner.Input) *planner.Network {
	network := addNetwork(input)
	network.Hash = "sha256:4f"
	network.Internal = true
	for i := range input.Desired {
		input.Desired[i].ObjectIDs["network:shop_default"] = ""
	}
	return network
}

// addDroppedInstallation adds the installation legacy, which the manifest does not
// list any more.
func addDroppedInstallation(input *planner.Input, repository string, missingCredentials ...string) {
	bundle := newBundleRef(repository, "2.3.0", 'l')
	input.Records.Installations["legacy"] = newRecordedInstallation(bundle, nil, nil)
	input.Uninstalls["legacy"] = planner.UninstallInput{
		MissingInputs: plan.InputNames{Credentials: missingCredentials},
	}
}
