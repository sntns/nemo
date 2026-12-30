package load

import (
	"cmp"
	"slices"
	"strings"

	"github.com/sntns/nemo/pkg/cnab"
	"github.com/sntns/nemo/pkg/contract"
	"github.com/sntns/nemo/pkg/records"
	"github.com/sntns/nemo/pkg/status"
)

// LayoutPrefix starts the address of an image that is in an OCI layout, on this
// disk alone.
const LayoutPrefix = "oci:"

// Bundle is a bundle that was read.
type Bundle struct {
	Address         string
	Repository      string
	Version         string
	Digest          string
	JSON            []byte
	Document        cnab.ExtendedBundle
	ContractVersion int
	// RegistryError is why the registry did not answer, if the bundle comes from the records
	// instead.
	RegistryError error
	// Images are where the target finds the images, by the name that the
	// bundle.json gives each.
	Images map[string]string
	// ImageSources are the images that nemo loads on the target, each with where
	// nemo reads it. It is nil for a bundle whose images the target pulls.
	ImageSources map[string]string
	// DeployedImages are what Images were at the last run of an installed bundle,
	// which may have moved since.
	DeployedImages map[string]string
	// Override is the compose document that is merged into that of the bundle.
	Override string
	// OverrideCredentials are the credentials that the override adds, each with the
	// variable that it fills.
	OverrideCredentials map[string]string
}

// DecodeBundle parses a bundle.json, and refuses a bundle that this nemo cannot
// run.
func DecodeBundle(address, repository, digest string, bundleJSON []byte) (Bundle, error) {
	document, err := cnab.UnmarshalBundle(bundleJSON)
	if err != nil {
		return Bundle{}, err
	}
	contractVersion, err := contract.ParseBundleVersion(address, document.Custom)
	if err != nil {
		return Bundle{}, err
	}
	return Bundle{
		Address:         address,
		Repository:      repository,
		Version:         document.Version,
		Digest:          digest,
		JSON:            bundleJSON,
		Document:        document,
		ContractVersion: contractVersion,
	}, nil
}

// ToRecord returns what the records keep of the bundle.
func (b Bundle) ToRecord() records.BundleRef {
	return records.BundleRef{
		Address:         b.Address,
		Repository:      b.Repository,
		Version:         b.Version,
		Digest:          b.Digest,
		ContractVersion: b.ContractVersion,
		HasStatusAction: b.HasStatusAction(),
		Images:          b.Images,
		ImageSources:    b.ImageSources,
	}
}

// Reference returns the name of the bundle in a message:
// registry.example.com/shop/api:1.4.0.
func (b Bundle) Reference() string {
	return strings.TrimPrefix(b.Address, "docker://")
}

// HasStatusAction returns true if the bundle declares CNAB's status action.
func (b Bundle) HasStatusAction() bool {
	_, ok := b.Document.Actions[status.Action]
	return ok
}

// FindStatusAction returns the action that gives the status of an installation: that
// of CNAB, or else that of Porter. It is empty if the bundle has none that leaves
// everything as it is.
func (b Bundle) FindStatusAction() string {
	for _, action := range []string{status.Action, status.PorterAction} {
		_, isDeclared := b.Document.Actions[action]
		if isDeclared && !b.IsModifyingAction(action) {
			return action
		}
	}
	return ""
}

// IsModifyingAction returns true if an action changes what is installed: install,
// upgrade, uninstall, and the bundle's own actions that it declares so.
func (b Bundle) IsModifyingAction(action string) bool {
	if action == status.Action {
		return false
	}
	customAction, isCustom := b.Document.Actions[action]
	return !isCustom || customAction.Modifies
}

// ListOutputPaths returns the paths of the outputs that an action writes, by name.
func (b Bundle) ListOutputPaths(action string) map[string]string {
	outputPaths := map[string]string{}
	for outputName, output := range b.Document.Outputs {
		if output.AppliesTo(action) {
			outputPaths[outputName] = output.Path
		}
	}
	return outputPaths
}

// InstallerImageName returns the name that the bundle gives the image of its
// installer.
func (b Bundle) InstallerImageName() string {
	if len(b.Document.InvocationImages) == 0 {
		return ""
	}
	return b.Document.InvocationImages[0].Image
}

// InstallerImage returns the image of the installer, by its digest if the bundle
// gives one.
func (b Bundle) InstallerImage() string {
	if len(b.Document.InvocationImages) == 0 {
		return ""
	}
	invocationImage := b.Document.InvocationImages[0]
	imageAddress, isRelocated := b.Images[invocationImage.Image]
	if isRelocated {
		return imageAddress
	}
	if invocationImage.Digest != "" && !strings.Contains(invocationImage.Image, "@") {
		return invocationImage.Image + "@" + invocationImage.Digest
	}
	return invocationImage.Image
}

// ListImages returns the image of the installer, then those that it deploys.
func (b Bundle) ListImages() []string {
	images := []string{b.InstallerImage()}
	for _, image := range b.Document.Images {
		images = append(images, cmp.Or(b.Images[image.Image], image.Image))
	}
	return images
}

// IsBuiltByNemo returns true if nemo built the bundle: its installer is gill.
func (b Bundle) IsBuiltByNemo() bool {
	return b.ContractVersion == contract.Version
}

// IsDockerRequired returns true if the installer drives a Docker.
func (b Bundle) IsDockerRequired() bool {
	return cnab.DockerExtension.RequiredBy(b.Document.Bundle)
}

// MustAccessTarget returns true if nemo gives the installer the way to the target.
// The installer of any other bundle knows its own way.
func (b Bundle) MustAccessTarget() bool {
	return b.IsBuiltByNemo() || b.IsDockerRequired()
}

// IsReservedInput returns true if a parameter or a credential is nemo's own: nemo
// fills it, and nobody can give it.
func (b Bundle) IsReservedInput(inputName string) bool {
	if !b.IsBuiltByNemo() {
		return false
	}
	return inputName == contract.CredentialOverride || slices.Contains(contract.ReservedParameters, inputName)
}

// listRequiredDependencies returns the bundles that this one requires, by alias.
func (b Bundle) listRequiredDependencies() map[string]cnab.Dependency {
	if b.Document.Dependencies == nil {
		return nil
	}
	return b.Document.Dependencies.Requires
}
