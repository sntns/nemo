package installation

import (
	"maps"
	"slices"

	"github.com/sntns/nemo/next/pkg/manifest"
)

// installationChange holds what the flags change in one installation.
type installationChange struct {
	installation string
	bundle       manifest.BundleRef
	version      string
	parameters   map[string]manifest.Value
	credentials  []manifest.Credential
}

// Apply writes the change in a manifest. It adds the installation if the manifest
// does not list it. What the flags do not give stays as it is.
func (change installationChange) Apply(stackManifest *manifest.Manifest) {
	index := slices.IndexFunc(stackManifest.Installations, func(installation manifest.Installation) bool {
		return installation.Name == change.installation
	})
	if index < 0 {
		stackManifest.Installations = append(stackManifest.Installations, manifest.Installation{Name: change.installation})
		index = len(stackManifest.Installations) - 1
	}
	installation := &stackManifest.Installations[index]

	if change.bundle != (manifest.BundleRef{}) {
		installation.Bundle = change.bundle
	} else if change.version != "" {
		installation.Bundle = manifest.BundleRef{
			Repository: installation.Bundle.Repository,
			Version:    change.version,
		}
	}

	if len(change.parameters) > 0 {
		parameters := map[string]manifest.Value{}
		maps.Copy(parameters, installation.Parameters)
		maps.Copy(parameters, change.parameters)
		installation.Parameters = parameters
	}

	for _, newCredential := range change.credentials {
		credentials := []manifest.Credential{}
		for _, credential := range installation.Credentials {
			if credential.Name != newCredential.Name {
				credentials = append(credentials, credential)
			}
		}
		installation.Credentials = append(credentials, newCredential)
	}
}
