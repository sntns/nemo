// Package inputs finds the parameters and the credentials of an installation. The
// first of these that gives a parameter wins: the command, the installation, the
// stack, an output, the default of the bundle. A credential is read from its source.
// The secret values are Secrets, and the records get a salted digest of them.
package inputs

import (
	"slices"

	"github.com/cnabio/cnab-go/secrets"

	"github.com/sntns/nemo/next/pkg/manifest"
	"github.com/sntns/nemo/next/pkg/records"
)

// Resolver resolves the inputs of the installations of a stack.
type Resolver struct {
	Manifest     *manifest.Manifest
	CallerInputs manifest.CallerInputs
	// TargetID is the target that the inputs are for. What is installed on another
	// one gives nothing here.
	TargetID records.TargetID
	// Sources reads the sources of the manifest. It is a cached store: see
	// NewCachedStore.
	Sources secrets.Store
}

// isAppliedTo returns true if an action takes the input that has this applyTo.
func isAppliedTo(applyTo []string, action string) bool {
	return len(applyTo) == 0 || slices.Contains(applyTo, action)
}

// findCredential returns the first credential of that name, which wins over the
// others.
func findCredential(credentials []manifest.Credential, credentialName string) (manifest.Credential, bool) {
	for _, credential := range credentials {
		if credential.Name == credentialName {
			return credential, true
		}
	}
	return manifest.Credential{}, false
}
