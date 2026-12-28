package load

import (
	"github.com/sntns/nemo/next/pkg/contract"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/records"
)

// InstalledBundles are the bundles of the records, for some installations.
type InstalledBundles struct {
	Bundles  map[string]RenderedBundle
	Problems errdefs.Diagnostics
}

// LoadInstalledBundles reads from the records the bundles of these installations,
// each with the override and the parameters of its last run.
func (l BundleLoader) LoadInstalledBundles(stackRecords *records.StackRecords, installationNames []string) InstalledBundles {
	installedBundles := InstalledBundles{
		Bundles: map[string]RenderedBundle{},
	}
	for _, installationName := range installationNames {
		recordedInstallation := stackRecords.Installations[installationName]
		bundle, err := LoadRecordedBundle(stackRecords, recordedInstallation.Bundle)
		if err != nil {
			installedBundles.Problems = append(installedBundles.Problems, errdefs.NewErrorDiagnostic(installationName, err, "reading the bundle from the records: %v", err))
			continue
		}
		bundle.DeployedImages = recordedInstallation.DeployedImages()

		override := ""
		recordedOverride := recordedInstallation.Inputs.Parameters[contract.ParameterOverride]
		if recordedOverride.Value != nil && bundle.IsBuiltByNemo() {
			override = string(*recordedOverride.Value)
		}
		overriddenBundle, err := bundle.addOverride(override)
		if err != nil {
			installedBundles.Problems = append(installedBundles.Problems, errdefs.NewErrorDiagnostic(installationName, err, "reading the bundle from the records: %v", err))
			continue
		}

		resources, err := l.Renderer.Render(RenderRequest{
			StackName:   l.Manifest.Name,
			Bundle:      overriddenBundle,
			Networks:    l.Manifest.Networks,
			Volumes:     l.Manifest.Volumes,
			VolumeTypes: l.Manifest.Target.Volumes,
			LookupVariable: func(variable string) (string, bool) {
				return overriddenBundle.lookupRecordedVariable(recordedInstallation.Inputs.Parameters, variable)
			},
		})
		if err != nil {
			installedBundles.Problems = append(installedBundles.Problems, errdefs.NewErrorDiagnostic(installationName, err, "reading the bundle from the records: %v", err))
			continue
		}
		installedBundles.Bundles[installationName] = RenderedBundle{
			Bundle:          overriddenBundle,
			BundleResources: resources,
		}
	}
	return installedBundles
}

// lookupRecordedVariable returns the value that a variable of the compose document
// had at the last run. It returns false for a secret, whose value is not recorded.
// A variable that has no parameter is empty, as for docker compose.
func (b Bundle) lookupRecordedVariable(recordedParameters map[string]records.InputValue, variable string) (string, bool) {
	for parameterName, parameter := range b.Document.Parameters {
		if parameter.Destination == nil || parameter.Destination.EnvironmentVariable != variable {
			continue
		}
		recordedParameter := recordedParameters[parameterName]
		if recordedParameter.Value == nil {
			return "", false
		}
		return string(*recordedParameter.Value), true
	}
	return "", true
}
