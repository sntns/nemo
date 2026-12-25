package manifest

// Installation is a bundle to install in the stack, under a name.
type Installation struct {
	Name        string           `json:"name"`
	Bundle      BundleRef        `json:"bundle,omitzero"`
	Parameters  map[string]Value `json:"parameters,omitempty"`
	Credentials []Credential     `json:"credentials,omitempty"`
	// Sensitive has the names of parameters to treat as secrets although the
	// bundle does not declare them so.
	Sensitive []string `json:"sensitive,omitempty"`
	// Override is a compose document that gill merges into that of the bundle.
	Override string `json:"override,omitempty"`
	// Dependencies has the installation that provides each dependency of the
	// bundle, by the alias of the dependency.
	Dependencies map[string]string `json:"dependencies,omitempty"`
	External     *External         `json:"external,omitempty"`
}

// BundleRef tells where the bundle of an installation is.
type BundleRef struct {
	Repository string `json:"repository,omitempty"`
	Version    string `json:"version,omitempty"`
	// Digest is optional. If it is set, nemo refuses a bundle with another
	// digest.
	Digest string `json:"digest,omitempty"`
	// File is the path of a bundle.json, or oci:PATH for an OCI layout.
	File string `json:"file,omitempty"`
}

// External is an installation that is managed outside the stack. nemo runs
// nothing for it, and reads its outputs in the manifest.
type External struct {
	// Repository is the repository of its bundle. An installation that requires
	// this bundle may then depend on it.
	Repository string            `json:"repository,omitempty"`
	Outputs    map[string]Source `json:"outputs,omitempty"`
}
