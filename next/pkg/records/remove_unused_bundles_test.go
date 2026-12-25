package records_test

import (
	"encoding/json"
	"maps"
	"slices"
	"testing"

	"github.com/sntns/nemo/next/pkg/records"
)

func TestRemoveUnusedBundles(t *testing.T) {
	stackRecords := &records.StackRecords{
		Bundles: map[string]json.RawMessage{
			"sha256:installed":       []byte(`{}`),
			"sha256:pending":         []byte(`{}`),
			"sha256:other-installed": []byte(`{}`),
			"sha256:other-pending":   []byte(`{}`),
			"sha256:unused":          []byte(`{}`),
		},
		Installations: map[string]*records.Installation{
			"api": {
				Bundle:     records.BundleRef{Digest: "sha256:installed"},
				PendingRun: &records.PendingRun{Bundle: records.BundleRef{Digest: "sha256:pending"}},
			},
			"web": {
				Bundle: records.BundleRef{Digest: "sha256:installed"},
				Runs:   []records.Run{{Digest: "sha256:unused"}},
			},
		},
		OtherTargets: map[string]*records.TargetRecords{
			"swarm k2x9": {
				Installations: map[string]*records.Installation{
					"api": {
						Bundle:     records.BundleRef{Digest: "sha256:other-installed"},
						PendingRun: &records.PendingRun{Bundle: records.BundleRef{Digest: "sha256:other-pending"}},
					},
				},
			},
		},
	}

	stackRecords.RemoveUnusedBundles()

	digests := slices.Sorted(maps.Keys(stackRecords.Bundles))
	expectedDigests := []string{"sha256:installed", "sha256:other-installed", "sha256:other-pending", "sha256:pending"}
	if !slices.Equal(digests, expectedDigests) {
		t.Errorf("expected the bundles %v, got %v", expectedDigests, digests)
	}
}
