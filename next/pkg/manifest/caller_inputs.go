package manifest

import (
	"maps"
	"slices"
)

// CallerInputs has the inputs that do not come from the manifest: the flags
// --param and --credential of the CLI, or the provider block in Terraform.
type CallerInputs struct {
	// Parameters and Credentials win over those of the manifest.
	Parameters  map[string]Value
	Credentials []Credential
	// Installations has inputs for one installation, by its name. The manifest
	// wins over them. In Terraform, they come from the provider block.
	Installations map[string]Inputs
	// AllStacks has inputs for every installation of every stack. The manifest
	// wins over them. One provider block is used by several stacks, so an input
	// of AllStacks or of Installations that no bundle uses is not a mistake.
	// All the parameters of the two are treated as secrets.
	AllStacks Inputs
}

// Inputs has parameters and credentials.
type Inputs struct {
	Parameters  map[string]Value
	Credentials []Credential
}

// MergeIntoInstallation returns an installation with all its inputs. Several places
// may give the same input. The first of these wins: Parameters and Credentials
// of the caller, the installation in the manifest, Installations of the caller,
// the stack in the manifest, AllStacks of the caller.
func (c CallerInputs) MergeIntoInstallation(stackManifest *Manifest, name string) Installation {
	installation, _ := stackManifest.FindInstallation(name)
	installation.Name = name
	installationInputs := c.Installations[name]

	// The last copy wins.
	parameters := map[string]Value{}
	maps.Copy(parameters, c.AllStacks.Parameters)
	maps.Copy(parameters, stackManifest.Parameters)
	maps.Copy(parameters, installationInputs.Parameters)
	maps.Copy(parameters, installation.Parameters)
	maps.Copy(parameters, c.Parameters)
	installation.Parameters = parameters

	// The first credential of a name wins.
	installation.Credentials = slices.Concat(
		c.Credentials,
		installation.Credentials,
		installationInputs.Credentials,
		stackManifest.Credentials,
		c.AllStacks.Credentials,
	)

	installation.Sensitive = slices.Concat(
		installation.Sensitive,
		slices.Collect(maps.Keys(installationInputs.Parameters)),
		slices.Collect(maps.Keys(c.AllStacks.Parameters)),
	)
	return installation
}
