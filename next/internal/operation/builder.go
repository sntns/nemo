// Package operation builds what an installer is run with, from the resolved inputs
// of an installation.
package operation

import (
	"github.com/google/go-containerregistry/pkg/authn"

	"github.com/sntns/nemo/next/internal/bus"
	"github.com/sntns/nemo/next/internal/images"
	"github.com/sntns/nemo/next/pkg/manifest"
	"github.com/sntns/nemo/next/pkg/plan"
	"github.com/sntns/nemo/next/pkg/status"
	"github.com/sntns/nemo/next/pkg/target"
)

// Builder builds the operations of a stack on one target.
type Builder struct {
	Manifest *manifest.Manifest
	TargetID target.Identity
	Events   *bus.Bus
	// Access returns how an installer reaches the target.
	Access func() (target.Access, error)
	// ImageLoader knows the names that the target has for the images.
	ImageLoader images.Loader
	// Keychain has the logins that gill pulls the images with.
	Keychain authn.Keychain
	NewRunID func() string
	// PreviousRunIDs is, by installation, the run that the next modifying run
	// follows.
	PreviousRunIDs map[string]string
}

// EventNodeID returns the node that the events of an action are about.
func EventNodeID(installationName, action string) string {
	if status.IsStatusAction(action) {
		return "status:" + installationName
	}
	return plan.NodeID(plan.KindInstallation, installationName)
}
