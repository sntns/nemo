package load

import "github.com/sntns/nemo/next/pkg/manifest"

// Installation is an installation whose inputs can be resolved: as the manifest has
// it, or as its last run left it.
type Installation struct {
	ManifestInstallation manifest.Installation
	Bundle               RenderedBundle
	// Dependencies are the installations that give what the bundle requires, by
	// alias.
	Dependencies map[string]string
	// RecordedReservedParameters are the parameters reserved for nemo, as the last run
	// had them. An installation of the manifest has none.
	RecordedReservedParameters map[string]string
}
