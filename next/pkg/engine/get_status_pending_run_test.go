package engine

import (
	"context"
	"testing"

	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/records"
	"github.com/sntns/nemo/next/pkg/records/memory"
)

// The installer of bucket may still be running, so nemo does not start a second one to
// read its status.
func TestGetStatusDoesNotAskABundleWithAPendingRun(t *testing.T) {
	// Given an installed bundle of another tool, whose upgrade has no recorded end
	t.Setenv("VENDOR_TOKEN", "s3cret")
	world := newFakeWorld(t)
	pushForeignBundle(t, world, "bucket", "1.0.0", newBucketDocument(t, "status", false))
	world.driver.RegisterProgram("registry.example.com/shop/bucket:1.0.0-installer", func(context.Context, driver.Operation, event.Sink) driver.Exit {
		return driver.Exit{}
	})
	shop := Stack{
		Manifest:       decodeManifest(t, manifestWithoutAPI+bucketYAML+bucketCredentialYAML),
		RecordsBackend: memory.New(nil),
	}
	_, err := world.engine.Up(t.Context(), shop, UpOptions{})
	if err != nil {
		t.Fatal(err)
	}
	changeStackRecords(t, world, shop, func(stackRecords *records.StackRecords) {
		bucket := stackRecords.Installations["bucket"]
		bucket.PendingRun = &records.PendingRun{
			ID:               "01UPGRADE",
			Action:           "upgrade",
			Target:           testTargetID,
			Bundle:           bucket.Bundle,
			InstallerStarted: true,
		}
	})
	actionCount := len(world.listActions())

	// When its status is read
	report, err := world.engine.GetStatus(t.Context(), shop, StatusOptions{})
	if err != nil {
		t.Fatal(err)
	}

	// Then nothing ran
	if got := world.listActions()[actionCount:]; len(got) > 0 {
		t.Errorf("expected no action, got %v", got)
	}
	if got := report.Installations[0].Status; got != nil {
		t.Errorf("expected no status for bucket, got %+v", got)
	}
}
