package apply_test

import (
	"testing"

	"github.com/sntns/nemo/next/internal/load"
	"github.com/sntns/nemo/next/pkg/driver/drivertest"
	"github.com/sntns/nemo/next/pkg/plan"
	"github.com/sntns/nemo/next/pkg/records"
)

// What is on the target was installed by the recorded bundle: the one that the
// manifest lists now may not know it.
func TestUninstallRunsTheRecordedBundle(t *testing.T) {
	// Given an installation whose recorded bundle is not the one of the manifest
	stack := newTestStack(t)
	stack.recordInstallation(t, records.Installation{
		Installed: true,
		LastAppliedRun: records.Run{
			Action: records.ActionInstall,
			Status: records.Succeeded,
			Target: testTargetID,
		},
	})
	recordedBundle := newBundle(t, apiJSON, drivertest.FailImage)
	recordedBundle.Digest = "sha256:01d"
	installedBundles := load.InstalledBundles{
		Bundles: map[string]load.RenderedBundle{"api": recordedBundle},
	}

	// When it is uninstalled
	_, err := stack.applier.Apply(t.Context(), newUpPlan(newAPINode(plan.ActionUninstall)), newBundlesWithNetwork(t), installedBundles)
	if err != nil {
		t.Fatal(err)
	}

	// Then the installer of the recorded bundle runs
	operations := stack.fakeDriver.Operations()
	if len(operations) != 1 || operations[0].Image != drivertest.FailImage {
		t.Errorf("expected the installer %s, got %+v", drivertest.FailImage, operations)
	}
}

// An uninstall that does not start removes nothing: what is installed did not change.
func TestUninstallWhoseInstallerDoesNotStart(t *testing.T) {
	stack := newTestStack(t)
	stack.recordInstallation(t, records.Installation{
		Installed: true,
		LastAppliedRun: records.Run{
			Action: records.ActionInstall,
			Status: records.Succeeded,
			Target: testTargetID,
		},
	})
	installedBundles := load.InstalledBundles{
		Bundles: map[string]load.RenderedBundle{
			"api": newBundle(t, apiJSON, drivertest.MissingImage),
		},
	}
	result, err := stack.applier.Apply(t.Context(), newUpPlan(newAPINode(plan.ActionUninstall)), load.ManifestBundles{}, installedBundles)
	if err != nil {
		t.Fatal(err)
	}

	if result.Status != records.Failed {
		t.Errorf("expected the command failed, got %s", result.Status)
	}
	installation := stack.applier.Recorder.StackRecords().Installations["api"]
	if !installation.Installed || installation.LastRun().Status != records.Failed {
		t.Errorf("expected api installed, with a failed uninstall, got %+v", installation)
	}
}
