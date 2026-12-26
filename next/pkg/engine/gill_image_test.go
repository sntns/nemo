package engine

import (
	"context"
	"testing"

	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/orchestrator"
	"github.com/sntns/nemo/next/pkg/orchestrator/orchestratortest"
	"github.com/sntns/nemo/next/pkg/plugin"
	"github.com/sntns/nemo/next/pkg/records"
	"github.com/sntns/nemo/next/pkg/records/memory"
	"github.com/sntns/nemo/next/pkg/target"
)

// gillImageOrchestrator keeps the image of gill that it is given when the volumes are
// listed: a Swarm lists those of its nodes with this image.
type gillImageOrchestrator struct {
	*orchestratortest.FakeOrchestrator
	getGillImage func() string
	gillImage    *string
}

func (o gillImageOrchestrator) ListVolumes(ctx context.Context) ([]target.VolumeSummary, error) {
	*o.gillImage = o.getGillImage()
	return o.FakeOrchestrator.ListVolumes(ctx)
}

// The image of gill is known even if the records only have a bundle that nemo built
// since the command recorded a run that it found on the target.
func TestDownVolumesWithoutRecords(t *testing.T) {
	world := newFakeWorld(t)
	gillImage := ""
	world.engine.plugins.Orchestrators = orchestrator.Factories{
		"swarm": func(config plugin.Config) (orchestrator.Orchestrator, error) {
			return gillImageOrchestrator{
				FakeOrchestrator: world.target.OpenStack(config.Stack),
				getGillImage:     config.GetGillImage,
				gillImage:        &gillImage,
			}, nil
		},
	}
	world.driver.AddRunObject(driver.RunObject{
		RunReference: driver.RunReference{
			Stack:        "shop",
			Installation: "database",
			RunID:        "01FIRST",
			Target:       testTargetID,
		},
		Action:   records.ActionInstall,
		Modifies: true,
		State:    driver.StateExited,
	}, driver.Exit{})

	stack := Stack{
		Manifest:       decodeManifest(t, manifestWithoutAPI),
		RecordsBackend: memory.New(nil),
	}
	_, err := world.engine.Down(t.Context(), stack, DownOptions{RemoveVolumes: true})
	if err != nil {
		t.Fatal(err)
	}

	expectedImage := "registry.example.com/shop/database:16.2.0-installer"
	if gillImage != expectedImage {
		t.Errorf("expected the image %q when the volumes are listed, got %q", expectedImage, gillImage)
	}
}
