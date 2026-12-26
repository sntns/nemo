package engine

import (
	"context"
	"maps"
	"slices"

	"github.com/sntns/nemo/next/internal/load"
	"github.com/sntns/nemo/next/pkg/errdefs"
)

// loadManifestBundles loads the bundles of the manifest for an up. What this nemo
// cannot do with them is added to their problems.
func (s *stackSession) loadManifestBundles(ctx context.Context, bundleLoader load.BundleLoader, installationNames []string) load.ManifestBundles {
	manifestBundles := bundleLoader.LoadManifestBundles(ctx, installationNames)

	var problems errdefs.Diagnostics
	if len(s.manifest.Networks) > 0 {
		problems = append(problems, errdefs.NewErrorDiagnostic("networks", errdefs.ErrNotImplemented, "not supported yet: declare the networks in the bundles"))
	}
	problems = append(problems, manifestBundles.Problems...)
	// The target is not connected yet, and this check does not need it.
	imageLoader := s.newImageLoader(targetConnection{})
	for _, installationName := range slices.Sorted(maps.Keys(manifestBundles.Bundles)) {
		problems = append(problems, imageLoader.CheckImagesReachable(installationName, manifestBundles.Bundles[installationName].Bundle)...)
	}
	manifestBundles.Problems = problems
	return manifestBundles
}
