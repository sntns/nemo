package plan

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"github.com/sntns/nemo/pkg/errdefs"
	"github.com/sntns/nemo/pkg/status"
)

// Terraform keeps a plan until its apply, which another version of nemo may run.
func TestPlanJSON(t *testing.T) {
	writtenPlan := &Plan{
		SchemaVersion: SchemaVersion,
		Stack:         "shop",
		Request: Request{
			Direction:       DirectionUp,
			Policy:          PolicyOnChange,
			Installations:   []string{"api", "web"},
			ForceRecreate:   []string{"web"},
			RemoveVolumes:   true,
			RemoveImages:    true,
			CreateOnly:      true,
			PreviousTargets: []string{"swarm old1"},
		},
		Serial: 7,
		Target: "swarm k2x9",
		Nodes: []Node{
			{
				ID:     "load:gill@sha256:1f",
				Kind:   KindImage,
				Name:   "gill@sha256:1f",
				Action: ActionLoad,
			},
			{
				ID:     "network:shop_default",
				Kind:   KindNetwork,
				Name:   "shop_default",
				Action: ActionCreate,
				Causes: []Cause{{Code: CauseNew}},
				Object: &Object{
					Kind:       KindNetwork,
					Name:       "shop_default",
					Hash:       "sha256:4e",
					Driver:     "overlay",
					Internal:   true,
					Options:    map[string]string{"encrypted": ""},
					DeclaredBy: []string{"api"},
				},
			},
			{
				ID:     "volume:shop_data",
				Kind:   KindVolume,
				Name:   "shop_data",
				Action: ActionRecreate,
				Causes: []Cause{{Code: CauseDeclarationChanged}},
				Object: &Object{
					Kind:   KindVolume,
					Name:   "shop_data",
					Hash:   "sha256:5d",
					Driver: "nfs",
				},
			},
			{
				ID:        "installation:api",
				Kind:      KindInstallation,
				Name:      "api",
				Action:    ActionUpgrade,
				Causes:    []Cause{{Code: CauseBundleChanged, Subject: "api", From: "1.4.0", To: "1.5.0"}},
				DependsOn: []string{"load:gill@sha256:1f", "network:shop_default", "volume:shop_data"},
				Bundle: &BundleRef{
					Address:    "docker://registry.example.com/shop/api:1.5.0",
					Repository: "registry.example.com/shop/api",
					Version:    "1.5.0",
					Digest:     "sha256:aa",
				},
				ParametersDigest:  "sha256:bb",
				UnknownParameters: []string{"db-url"},
				ForceRecreate:     true,
			},
			{
				ID:        "installation:web",
				Kind:      KindInstallation,
				Name:      "web",
				Action:    ActionInstall,
				Causes:    []Cause{{Code: CauseNew}},
				DependsOn: []string{"installation:api"},
			},
		},
		Versions: map[string]string{"api": "1.5.0"},
		Warnings: errdefs.Diagnostics{{
			Severity: errdefs.SeverityWarning,
			Subject:  "installation:api",
			Summary:  "its images stay",
			Detail:   "nothing removes them",
			Remedy: errdefs.Remedy{
				Code:         errdefs.RemedyGiveCredential,
				Installation: "api",
				Inputs:       []string{"token"},
			},
		}},
		Notes: errdefs.Diagnostics{{Severity: errdefs.SeverityInfo, Summary: "the last run ended while nemo was not running"}},
		Statuses: map[string]status.Result{
			"api": {
				State: status.Ready,
				Report: status.Report{
					Status:     status.Ready,
					Message:    "all run",
					Components: map[string]status.Report{"db": {Status: status.Pending}},
				},
			},
		},
		Pins: map[string]Pin{
			"api": {
				BundleDigest:     "sha256:aa",
				ParametersDigest: "sha256:bb",
				SecretNames:      InputNames{Credentials: []string{"token"}, Parameters: []string{"key"}},
			},
		},
	}

	document, err := json.MarshalIndent(writtenPlan, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	document = append(document, '\n')
	if os.Getenv("UPDATE_GOLDEN") != "" {
		if err := os.WriteFile("testdata/plan.golden.json", document, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	expectedDocument, err := os.ReadFile("testdata/plan.golden.json")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(document, expectedDocument) {
		t.Errorf("expected %s, got %s", expectedDocument, document)
	}

	readPlan := &Plan{}
	if err := json.Unmarshal(expectedDocument, readPlan); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(readPlan, writtenPlan) {
		t.Errorf("expected %+v, got %+v", writtenPlan, readPlan)
	}
}
