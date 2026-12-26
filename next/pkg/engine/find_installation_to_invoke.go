package engine

import (
	"context"

	"github.com/sntns/nemo/next/internal/load"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/records"
)

// findInstallationToInvoke returns the installation that an action runs on. If it is
// installed, it is the one of the records. Otherwise it is the one of the manifest,
// for an action that needs no installation.
func (s *stackSession) findInstallationToInvoke(ctx context.Context, connection targetConnection, stackRecords *records.StackRecords, installationName string) (load.Installation, error) {
	bundleLoader := s.newBundleLoader()
	if isPresent(stackRecords, installationName) {
		installedBundles := bundleLoader.LoadInstalledBundles(stackRecords, []string{installationName})
		if len(installedBundles.Problems) > 0 {
			return load.Installation{}, installedBundles.Problems
		}
		return s.newInputResolver(connection).RestoreInstallation(stackRecords, installationName, installedBundles.Bundles[installationName])
	}

	manifestBundles := bundleLoader.LoadManifestBundles(ctx, []string{installationName})
	if len(manifestBundles.Problems) > 0 {
		return load.Installation{}, manifestBundles.Problems
	}
	installation, isInManifest := manifestBundles.Installations[installationName]
	if !isInManifest {
		return load.Installation{}, errdefs.Errorf(errdefs.ErrNotFound, "installation %s not found in %s or in the records", installationName, s.manifest.DisplayName())
	}
	return installation, nil
}

// isPresent returns true if the records have the installation on the target.
func isPresent(stackRecords *records.StackRecords, installationName string) bool {
	return stackRecords != nil && stackRecords.Installations[installationName].IsPresent()
}
