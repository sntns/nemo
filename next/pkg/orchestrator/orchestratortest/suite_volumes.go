package orchestratortest

import (
	"errors"
	"maps"
	"slices"
	"testing"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/orchestrator"
	"github.com/sntns/nemo/next/pkg/target"
)

// testVolumes checks an orchestrator.VolumeManager. It has the cases of
// testNetworks, except the recreation, because nemo never recreates a volume.
func testVolumes(t *testing.T, newHarness func(t *testing.T) Harness) {
	t.Run("create, inspect, list and remove", func(t *testing.T) {
		harness := newHarness(t)
		volumeManager := harness.Open("shop").(orchestrator.VolumeManager)
		otherVolumeManager := harness.Open("blog").(orchestrator.VolumeManager)
		volume := target.Volume{
			Name:    "shop_data",
			Hash:    "sha256:5d",
			Options: harness.VolumeOptions,
			Labels:  map[string]string{"backup": "daily"},
		}

		inspection := inspectVolume(t, volumeManager, volume)
		if inspection.Exists {
			t.Fatalf("expected no volume before its creation, got %+v", inspection)
		}

		if err := volumeManager.CreateVolume(t.Context(), volume); err != nil {
			t.Fatal(err)
		}
		inspection = inspectVolume(t, volumeManager, volume)
		if !inspection.Exists || !inspection.OwnedByStack {
			t.Fatalf("expected a volume of the stack after its creation, got %+v", inspection)
		}
		if inspection.ID == "" {
			t.Error("expected an ID")
		}
		if inspection.Volume.Name != volume.Name {
			t.Errorf("expected the name %q, got %q", volume.Name, inspection.Volume.Name)
		}
		if inspection.Volume.Hash != volume.Hash {
			t.Errorf("expected the hash %q, got %q", volume.Hash, inspection.Volume.Hash)
		}
		if !maps.Equal(inspection.Volume.Labels, volume.Labels) {
			t.Errorf("expected the labels %v, got %v", volume.Labels, inspection.Volume.Labels)
		}
		checkVolumeList(t, volumeManager, []target.VolumeSummary{{Name: volume.Name}})
		checkVolumeList(t, otherVolumeManager, nil)

		err := volumeManager.CreateVolume(t.Context(), volume)
		if !errors.Is(err, errdefs.ErrAlreadyExists) {
			t.Fatalf("expected ErrAlreadyExists for a second creation, got %v", err)
		}

		if err := volumeManager.RemoveVolume(t.Context(), volume.Name); err != nil {
			t.Fatal(err)
		}
		inspection = inspectVolume(t, volumeManager, volume)
		if inspection.Exists {
			t.Fatalf("expected no volume after its removal, got %+v", inspection)
		}
		checkVolumeList(t, volumeManager, nil)
		if err := volumeManager.RemoveVolume(t.Context(), volume.Name); err != nil {
			t.Fatalf("expected a second removal to succeed, got %v", err)
		}
	})

	t.Run("defaults of the target", func(t *testing.T) {
		harness := newHarness(t)
		volumeManager := harness.Open("shop").(orchestrator.VolumeManager)
		volume := target.Volume{Name: "shop_data", Hash: "sha256:5d", Options: harness.VolumeOptions}
		if err := volumeManager.CreateVolume(t.Context(), volume); err != nil {
			t.Fatal(err)
		}
		inspection := inspectVolume(t, volumeManager, volume)
		if inspection.Volume.Driver != "" {
			t.Errorf("expected no driver, because the declaration has none, got %q", inspection.Volume.Driver)
		}
		for option, value := range inspection.Volume.Options {
			if harness.VolumeOptions[option] != value {
				t.Errorf("expected no option but those of the declaration, got %s=%q", option, value)
			}
		}
	})

	t.Run("inspect several", func(t *testing.T) {
		harness := newHarness(t)
		volumeManager := harness.Open("shop").(orchestrator.VolumeManager)
		volume := target.Volume{Name: "shop_data", Hash: "sha256:5d", Options: harness.VolumeOptions}
		missingVolume := target.Volume{Name: "shop_cache", Options: harness.VolumeOptions}
		userVolume := target.Volume{Name: "shop_files", Options: harness.VolumeOptions}
		if err := volumeManager.CreateVolume(t.Context(), volume); err != nil {
			t.Fatal(err)
		}
		harness.AddInstallationVolume("", "", userVolume)

		inspections, err := volumeManager.InspectVolumes(t.Context(), []target.Volume{
			missingVolume,
			volume,
			userVolume,
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(inspections) != 3 {
			t.Fatalf("expected 3 inspections, got %d", len(inspections))
		}
		if inspections[0].Exists {
			t.Errorf("expected the first volume to be missing, got %+v", inspections[0])
		}
		if !inspections[1].Exists || !inspections[1].OwnedByStack {
			t.Errorf("expected the second volume to be the one of the stack, got %+v", inspections[1])
		}
		if !inspections[2].Exists || inspections[2].OwnedByStack {
			t.Errorf("expected the third volume to exist, and not to be of the stack, got %+v", inspections[2])
		}
	})

	t.Run("a volume of the user", func(t *testing.T) {
		harness := newHarness(t)
		volumeManager := harness.Open("shop").(orchestrator.VolumeManager)
		volume := target.Volume{Name: "shop_data", Hash: "sha256:5d", Options: harness.VolumeOptions}
		harness.AddInstallationVolume("", "", volume)

		inspection := inspectVolume(t, volumeManager, volume)
		if !inspection.Exists || inspection.OwnedByStack {
			t.Fatalf("expected a volume that is not of the stack, got %+v", inspection)
		}
		checkVolumeList(t, volumeManager, nil)

		err := volumeManager.RemoveVolume(t.Context(), volume.Name)
		if !errors.Is(err, errdefs.ErrPrecondition) {
			t.Fatalf("expected ErrPrecondition for its removal, got %v", err)
		}
		err = volumeManager.CreateVolume(t.Context(), volume)
		if !errors.Is(err, errdefs.ErrAlreadyExists) {
			t.Fatalf("expected ErrAlreadyExists for its creation, got %v", err)
		}
	})

	t.Run("a volume of an installer", func(t *testing.T) {
		harness := newHarness(t)
		volumeManager := harness.Open("shop").(orchestrator.VolumeManager)
		harness.AddInstallationVolume("shop", "api", target.Volume{Name: "shop_uploads", Options: harness.VolumeOptions})
		checkVolumeList(t, volumeManager, []target.VolumeSummary{{Name: "shop_uploads", Installation: "api"}})
	})
}

func inspectVolume(t *testing.T, volumeManager orchestrator.VolumeManager, volume target.Volume) target.VolumeInspection {
	t.Helper()
	inspections, err := volumeManager.InspectVolumes(t.Context(), []target.Volume{volume})
	if err != nil {
		t.Fatal(err)
	}
	if len(inspections) != 1 {
		t.Fatalf("expected one inspection of volume %s, got %d", volume.Name, len(inspections))
	}
	return inspections[0]
}

func checkVolumeList(t *testing.T, volumeManager orchestrator.VolumeManager, expectedVolumes []target.VolumeSummary) {
	t.Helper()
	volumes, err := volumeManager.ListVolumes(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(volumes, expectedVolumes) {
		t.Fatalf("expected the volumes %+v, got %+v", expectedVolumes, volumes)
	}
}
