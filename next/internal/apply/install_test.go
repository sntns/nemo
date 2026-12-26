package apply_test

import (
	"context"
	"strings"
	"testing"

	"github.com/sntns/nemo/next/internal/load"
	"github.com/sntns/nemo/next/pkg/contract"
	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/driver/drivertest"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/manifest"
	"github.com/sntns/nemo/next/pkg/plan"
	"github.com/sntns/nemo/next/pkg/records"
	"github.com/sntns/nemo/next/pkg/target"
)

// No installer runs without a credential that it requires, whatever the plan says.
func TestInstallWithoutRequiredCredential(t *testing.T) {
	stack := newTestStack(t)
	bundle := newBundle(t, apiWithTokenJSON, drivertest.SucceedImage)
	bundle.ContractVersion = contract.Version
	result, err := stack.applier.Apply(t.Context(), newUpPlan(newAPINode(plan.ActionInstall)), newManifestBundles(bundle), load.InstalledBundles{})
	if err != nil {
		t.Fatal(err)
	}

	nodeResult := result.Nodes[0]
	if !strings.Contains(nodeResult.Error, "required credentials were not provided: token") {
		t.Errorf("expected the missing credential, got %q", nodeResult.Error)
	}
	remedy := errdefs.AsDiagnostics(nodeResult.Err)[0].Remedy
	if remedy.Code != errdefs.RemedyGiveCredential {
		t.Errorf("expected the remedy %v, got %v", errdefs.RemedyGiveCredential, remedy)
	}
	if len(stack.fakeDriver.Operations()) > 0 {
		t.Errorf("expected no installer started, got %v", stack.fakeDriver.Operations())
	}
}

// The next plan compares the manifest with the recorded inputs: one that is missing
// there would look changed, or its change would not be seen.
func TestInstallRecordsItsInputs(t *testing.T) {
	stack := newTestStack(t)
	bundle := newBundle(t, apiWithTokenJSON, drivertest.SucceedImage)
	bundle.ContractVersion = contract.Version
	token := manifest.Credential{
		Name:   "token",
		Source: manifest.Source{Key: "env", Value: "TOKEN"},
	}
	installNode := newAPINode(plan.ActionInstall)
	installNode.ForceRecreate = true
	_, err := stack.applier.Apply(t.Context(), newUpPlan(installNode), newManifestBundles(bundle, token), load.InstalledBundles{})
	if err != nil {
		t.Fatal(err)
	}

	installation := stack.applier.Recorder.StackRecords().Installations["api"]
	if installation == nil || installation.LastRun().Status != records.Succeeded {
		t.Fatalf("expected api installed, got %+v", installation)
	}
	if installation.Inputs.Credentials["token"].Digest == "" {
		t.Errorf("expected the token recorded, got %+v", installation.Inputs)
	}
	installerSettings := string(stack.fakeDriver.Operations()[0].Files[contract.InstallerSettingsPath])
	if !strings.Contains(installerSettings, `"forceRecreate":true`) {
		t.Errorf("expected the services recreated, got the settings %s", installerSettings)
	}
}

// The records have the IDs of the networks that an installation uses before its
// installer runs.
func TestInstallRecordsTheObjectsThatItUses(t *testing.T) {
	stack := newTestStack(t)
	var pendingObjectIDs map[string]string
	stack.fakeDriver.RegisterProgram(drivertest.SucceedImage, func(context.Context, driver.Operation, event.Sink) driver.Exit {
		pendingObjectIDs = stack.applier.Recorder.StackRecords().Installations["api"].PendingRun.Inputs.ObjectIDs
		return driver.Exit{}
	})
	installNode := newAPINode(plan.ActionInstall)
	installNode.DependsOn = []string{"network:shop_default"}
	_, err := stack.applier.Apply(t.Context(), newUpPlan(newNetworkNode(plan.ActionCreate), installNode), newBundlesWithNetwork(t), load.InstalledBundles{})
	if err != nil {
		t.Fatal(err)
	}

	networkInspections, err := stack.applier.NetworkManager.InspectNetworks(t.Context(), []target.Network{{Name: "shop_default"}})
	if err != nil {
		t.Fatal(err)
	}
	networkID := networkInspections[0].ID
	if networkID == "" {
		t.Fatal("expected the network created")
	}
	if pendingObjectIDs["network:shop_default"] != networkID {
		t.Errorf("expected the network %s in the pending run, got %v", networkID, pendingObjectIDs)
	}
	objectIDs := stack.applier.Recorder.StackRecords().Installations["api"].Inputs.ObjectIDs
	if objectIDs["network:shop_default"] != networkID {
		t.Errorf("expected the network %s recorded, got %v", networkID, objectIDs)
	}
}
