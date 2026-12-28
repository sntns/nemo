package planinput

import (
	"maps"
	"slices"

	"github.com/sntns/nemo/next/internal/didyoumean"
	"github.com/sntns/nemo/next/internal/load"
	"github.com/sntns/nemo/next/pkg/errdefs"
)

// listUnusedNetworks returns a warning for each network of the manifest that no bundle
// declares: its key may be misspelled.
func (b Builder) listUnusedNetworks(bundles map[string]load.RenderedBundle) errdefs.Diagnostics {
	var declaredNetworks []string
	for _, installationName := range slices.Sorted(maps.Keys(bundles)) {
		declaredNetworks = append(declaredNetworks, bundles[installationName].NetworkKeys...)
	}

	var warnings errdefs.Diagnostics
	for _, networkKey := range slices.Sorted(maps.Keys(b.Manifest.Networks)) {
		if slices.Contains(declaredNetworks, networkKey) {
			continue
		}
		warnings = append(warnings, errdefs.Diagnostic{
			Severity: errdefs.SeverityWarning,
			Subject:  b.Manifest.Name,
			Summary:  "network " + networkKey + " of the manifest is not declared by any bundle",
			Detail:   didyoumean.FormatSuggestion(networkKey, declaredNetworks),
		})
	}
	return warnings
}

// listUnusedVolumes returns a warning for each volume of the manifest that no bundle
// declares: its key may be misspelled.
func (b Builder) listUnusedVolumes(bundles map[string]load.RenderedBundle) errdefs.Diagnostics {
	var declaredVolumes []string
	for _, installationName := range slices.Sorted(maps.Keys(bundles)) {
		declaredVolumes = append(declaredVolumes, bundles[installationName].VolumeKeys...)
	}

	var warnings errdefs.Diagnostics
	for _, volumeKey := range slices.Sorted(maps.Keys(b.Manifest.Volumes)) {
		if slices.Contains(declaredVolumes, volumeKey) {
			continue
		}
		warnings = append(warnings, errdefs.Diagnostic{
			Severity: errdefs.SeverityWarning,
			Subject:  b.Manifest.Name,
			Summary:  "volume " + volumeKey + " of the manifest is not declared by any bundle",
			Detail:   didyoumean.FormatSuggestion(volumeKey, declaredVolumes),
		})
	}
	return warnings
}
