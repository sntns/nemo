// Package load reads the bundles that a command works with: those that the
// manifest lists, from where they are, and those that are installed, from the
// records.
package load

import (
	"github.com/sntns/nemo/next/pkg/bundle"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/manifest"
)

// BundleLoader loads the bundles of one stack.
type BundleLoader struct {
	Manifest     *manifest.Manifest
	CallerInputs manifest.CallerInputs
	Source       bundle.Source
	Renderer     Renderer
	Events       event.Sink
	// Digests are those of the plan that is applied, by installation: a tag may
	// have moved since the plan was made.
	Digests map[string]string
	// InstallersRunOutsideTarget is true if the installers do not run on the target.
	InstallersRunOutsideTarget bool
}
