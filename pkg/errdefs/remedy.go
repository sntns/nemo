package errdefs

// Remedy is what to do about a diagnostic. It is a code and not a text because each
// front end has its own way to do it: a flag of a command, an attribute of a
// Terraform configuration. Each RemedyCode says which other fields it has.
type Remedy struct {
	Code         RemedyCode `json:"code"`
	Stack        string     `json:"stack,omitempty"`
	Installation string     `json:"installation,omitempty"`
	// Target is the kind and the ID of a target, such as "swarm k2x9".
	Target string `json:"target,omitempty"`
	// Host or Context is the last known address of Target. Both are empty if it is
	// not known.
	Host    string `json:"host,omitempty"`
	Context string `json:"context,omitempty"`
	// Inputs are the names of the credentials or of the parameters to give.
	Inputs []string `json:"inputs,omitempty"`
	// Dependency is the alias of a dependency in the bundle of Installation.
	Dependency string `json:"dependency,omitempty"`
	// BundleAddress is the address of the bundle of Installation.
	BundleAddress string `json:"bundleAddress,omitempty"`
}

// RemedyCode identifies a remedy. The values are stable.
type RemedyCode string

const (
	// RemedyGiveCredential: give the credentials in Inputs to Installation.
	RemedyGiveCredential RemedyCode = "give credential"
	// RemedyGiveCredentialAgain: give again the credentials in Inputs, which the
	// uninstall of Installation needs.
	RemedyGiveCredentialAgain RemedyCode = "give credential again"
	// RemedyGiveParameterAgain: give again the parameters in Inputs, which the
	// uninstall of Installation needs.
	RemedyGiveParameterAgain RemedyCode = "give parameter again"
	// RemedyGiveOutput: give the value of an output of Installation, which is external.
	RemedyGiveOutput RemedyCode = "give output"
	// RemedyBindDependency: choose the installation that provides Dependency to
	// Installation.
	RemedyBindDependency RemedyCode = "bind dependency"
	// RemedyKeepImages: do not ask to remove the images.
	RemedyKeepImages RemedyCode = "keep images"
	// RemedyCopyBundle: copy the bundle at BundleAddress to a registry.
	RemedyCopyBundle RemedyCode = "copy bundle"
	// RemedyRestoreInstaller: the installer of Installation, in Stack, no longer exists
	// anywhere.
	RemedyRestoreInstaller RemedyCode = "restore installer"
	// RemedyReadRunResult: use Target, which has the end of a run of Stack, so that
	// nemo can read it.
	RemedyReadRunResult RemedyCode = "read run result"
	// RemedyUninstallFromTarget: uninstall Stack from Target, which is at Host or in
	// Context, if it is no longer wanted there. If both are empty, the manifest has to
	// give this target again.
	RemedyUninstallFromTarget RemedyCode = "uninstall from target"
	// RemedyFindRecords: use the records of what is running, which are in another
	// place.
	RemedyFindRecords RemedyCode = "find records"
)
