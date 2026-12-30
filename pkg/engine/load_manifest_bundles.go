package engine

import (
	"context"
	"maps"
	"slices"

	"github.com/sntns/nemo/internal/load"
	"github.com/sntns/nemo/pkg/errdefs"
	"github.com/sntns/nemo/pkg/records"
)

// loadManifestBundles loads the bundles of the manifest for an up. What this nemo
// cannot do with them is added to their problems.
func (s *stackSession) loadManifestBundles(ctx context.Context, bundleLoader load.BundleLoader, stackRecords *records.StackRecords, installationNames []string) load.ManifestBundles {
	manifestBundles := bundleLoader.LoadManifestBundles(ctx, stackRecords, installationNames)

	var problems errdefs.Diagnostics
	problems = append(problems, manifestBundles.Problems...)
	// The target is not connected yet, and this check does not need it.
	imageLoader := s.newImageLoader(targetConnection{})
	for _, installationName := range slices.Sorted(maps.Keys(manifestBundles.Bundles)) {
		problems = append(problems, imageLoader.CheckImagesReachable(installationName, manifestBundles.Bundles[installationName].Bundle)...)
	}
	manifestBundles.Problems = problems
	return manifestBundles
}
