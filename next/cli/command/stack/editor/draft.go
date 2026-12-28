package editor

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/sntns/nemo/next/pkg/engine"
	"github.com/sntns/nemo/next/pkg/manifest"
)

// kubernetesName is the name of the orchestrator that has a kubeconfig.
const kubernetesName = "kubernetes"

// bundleSource is where the bundles that only have a version are.
type bundleSource string

const (
	bundlesInRegistry bundleSource = "registry"
	bundlesInFolder   bundleSource = "folder"
	// bundlesAtRemote is for any other remote, which the person writes.
	bundlesAtRemote bundleSource = "remote"
)

// dockerSource is how the manifest gives its Docker.
type dockerSource string

const (
	dockerOfEnvironment dockerSource = "environment"
	dockerAtHost        dockerSource = "host"
	dockerInContext     dockerSource = "context"
)

// draft is the manifest that the editor changes, with what the editor needs to ask its
// questions.
type draft struct {
	mode        Mode
	manifest    *manifest.Manifest
	engine      Engine
	reader      *reader
	isNameTaken func(name string) bool
	// initialName is the name that the manifest had when the editor was opened.
	initialName string
	// isNameGiven is true if the person cannot change the name of the stack: the command gave
	// it, or the stack is saved with it.
	isNameGiven bool
	// bundleSource and dockerSource are answers that the manifest only shows after the
	// next question, which asks for the address.
	bundleSource bundleSource
	dockerSource dockerSource
	// hasFolderRemote is true if the bundles were in a folder when the editor was opened.
	hasFolderRemote bool
	// isOrchestratorChosen is false for a new stack until the person chooses. No
	// orchestrator is a choice too.
	isOrchestratorChosen bool
	// reviewLines and questions are kept until forgetLists, because they are used at each
	// move of the cursor. They are nil if they must be listed again.
	reviewLines []reviewLine
	questions   []question
}

// forgetLists is called when the manifest changes, or when a bundle is read.
func (d *draft) forgetLists() {
	d.reviewLines = nil
	d.questions = nil
}

func newDraft(ctx context.Context, nemoEngine Engine, stackManifest *manifest.Manifest, options Options) *draft {
	newDraft := &draft{
		mode:         options.Mode,
		manifest:     stackManifest,
		engine:       nemoEngine,
		reader:       newReader(ctx, nemoEngine),
		isNameTaken:  options.IsNameTaken,
		initialName:  stackManifest.Name,
		isNameGiven:  options.Mode == ModeEdit || options.Mode == ModeCreate && stackManifest.Name != "",
		bundleSource: findBundleSource(stackManifest.Remote),
		dockerSource: dockerOfEnvironment,

		hasFolderRemote:      findBundleSource(stackManifest.Remote) == bundlesInFolder,
		isOrchestratorChosen: options.Mode != ModeCreate,
	}
	if stackManifest.Target.Host != "" {
		newDraft.dockerSource = dockerAtHost
	}
	if stackManifest.Target.Context != "" {
		newDraft.dockerSource = dockerInContext
	}
	return newDraft
}

const (
	registryPrefix = "docker://"
	registrySuffix = "/{{.Component}}:{{.Version}}"
	folderPrefix   = "oci:"
	folderSuffix   = "/{{.Component}}.oci"
)

func findBundleSource(remote string) bundleSource {
	if remote == "" {
		return bundlesInRegistry
	}
	if _, isRegistry := parseRegistryRemote(remote); isRegistry {
		return bundlesInRegistry
	}
	if _, isFolder := parseFolderRemote(remote); isFolder {
		return bundlesInFolder
	}
	return bundlesAtRemote
}

// parseRegistryRemote returns the registry of a remote that the editor can write:
// registry.example.com/shop for
// docker://registry.example.com/shop/{{ .Component }}:{{ .Version }}.
func parseRegistryRemote(remote string) (registry string, ok bool) {
	return cutPrefixAndSuffix(remote, registryPrefix, registrySuffix)
}

// parseFolderRemote returns the folder of a remote that the editor can write: /media/kit
// for oci:/media/kit/{{ .Component }}.oci.
func parseFolderRemote(remote string) (folder string, ok bool) {
	folder, ok = cutPrefixAndSuffix(remote, folderPrefix, folderSuffix)
	return filepath.FromSlash(folder), ok
}

func cutPrefixAndSuffix(remote, prefix, suffix string) (string, bool) {
	// A template may have spaces in its braces, or not, and the backslashes of Windows.
	remote = filepath.ToSlash(remote)
	remote = strings.NewReplacer("{{ ", "{{", " }}", "}}").Replace(remote)
	withoutPrefix, hasPrefix := strings.CutPrefix(remote, prefix)
	address, hasSuffix := strings.CutSuffix(withoutPrefix, suffix)
	if !hasPrefix || !hasSuffix || strings.Contains(address, "{{") {
		return "", false
	}
	return address, true
}

// isAtRemote is true if the address of the bundle of an installation comes from the remote
// of the manifest. The editor adds and removes only these: it keeps the others.
func isAtRemote(installation manifest.Installation) bool {
	return installation.External == nil && installation.Bundle.File == "" && installation.Bundle.Repository == ""
}

// listRemoteInstallations returns the names of the installations whose bundles are at the
// remote, in their order.
func (d *draft) listRemoteInstallations() []string {
	var installationNames []string
	for _, installation := range d.manifest.Installations {
		if isAtRemote(installation) {
			installationNames = append(installationNames, installation.Name)
		}
	}
	return installationNames
}

// setRemoteInstallations keeps the installations at the remote that are in this list, as
// they are, and adds the others. It keeps once the one that a manifest lists twice.
func (d *draft) setRemoteInstallations(installationNames []string) {
	var installations []manifest.Installation
	isKept := map[string]bool{}
	for _, installation := range d.manifest.Installations {
		if isAtRemote(installation) && (!slices.Contains(installationNames, installation.Name) || isKept[installation.Name]) {
			continue
		}
		installations = append(installations, installation)
		isKept[installation.Name] = true
	}
	commonVersion := d.findCommonVersion()
	for _, installationName := range installationNames {
		if _, isListed := d.manifest.FindInstallation(installationName); isListed {
			continue
		}
		installations = append(installations, manifest.Installation{
			Name:   installationName,
			Bundle: manifest.BundleRef{Version: commonVersion},
		})
	}
	d.manifest.Installations = installations
}

// checkDependencies refuses to remove an installation that the manifest gives to another one
// as its dependency: the editor does not change the dependencies.
func (d *draft) checkDependencies(remoteInstallationNames []string) error {
	for _, installation := range d.manifest.Installations {
		isKept := !isAtRemote(installation) || slices.Contains(remoteInstallationNames, installation.Name)
		if !isKept {
			continue
		}
		for alias, dependencyName := range installation.Dependencies {
			dependency, isListed := d.manifest.FindInstallation(dependencyName)
			if isListed && isAtRemote(dependency) && !slices.Contains(remoteInstallationNames, dependencyName) {
				return fmt.Errorf("%s uses %s as its dependency %s: keep it, or first change dependencies in the manifest", installation.Name, dependencyName, alias)
			}
		}
	}
	return nil
}

// listVersions returns the different versions of the bundles at the remote.
func (d *draft) listVersions() []string {
	var versions []string
	for _, installation := range d.manifest.Installations {
		version := installation.Bundle.Version
		if isAtRemote(installation) && version != "" && !slices.Contains(versions, version) {
			versions = append(versions, version)
		}
	}
	return versions
}

// findCommonVersion returns the version of the bundles at the remote, or an empty string if
// they have several.
func (d *draft) findCommonVersion() string {
	versions := d.listVersions()
	if len(versions) != 1 {
		return ""
	}
	return versions[0]
}

// setVersion changes the version of a bundle. Its digest is that of the former version, so
// nemo would refuse the new one with it.
func (d *draft) setVersion(installationName, version string) {
	for i := range d.manifest.Installations {
		installation := &d.manifest.Installations[i]
		if installation.Name == installationName && installation.Bundle.Version != version {
			installation.Bundle.Version = version
			installation.Bundle.Digest = ""
		}
	}
}

// getBundleAddress returns the address of the bundle of an installation, or an empty string
// if the manifest does not give it yet.
func (d *draft) getBundleAddress(installation manifest.Installation) string {
	if installation.External != nil {
		return ""
	}
	if installation.Bundle.File == "" && (installation.Bundle.Version == "" || d.manifest.Remote == "" && installation.Bundle.Repository == "") {
		return ""
	}
	address, err := d.manifest.BundleAddress(installation)
	if err != nil {
		return "" // Validate says why
	}
	isFile := !strings.HasPrefix(address, registryPrefix) && !strings.HasPrefix(address, folderPrefix)
	if installation.Bundle.Digest != "" && !isFile {
		// The tag may have moved: the digest gives the bundle that nemo up installs.
		address += "@" + installation.Bundle.Digest
	}
	return address
}

// findBundle returns the description of the bundle of an installation, or nil if it is not
// read.
func (d *draft) findBundle(installation manifest.Installation) *engine.BundleInfo {
	return d.reader.bundles[d.getBundleAddress(installation)].bundleInfo
}

// getParameters returns the parameters of an installation, or those of the stack if
// installationName is empty.
func (d *draft) getParameters(installationName string) *map[string]manifest.Value {
	for i := range d.manifest.Installations {
		if installationName != "" && d.manifest.Installations[i].Name == installationName {
			return &d.manifest.Installations[i].Parameters
		}
	}
	return &d.manifest.Parameters
}

// getCredentials returns the credentials of an installation, or those of the stack if
// installationName is empty.
func (d *draft) getCredentials(installationName string) *[]manifest.Credential {
	for i := range d.manifest.Installations {
		if installationName != "" && d.manifest.Installations[i].Name == installationName {
			return &d.manifest.Installations[i].Credentials
		}
	}
	return &d.manifest.Credentials
}

// areBundlesRead is true if the bundle of every installation was read.
func (d *draft) areBundlesRead() bool {
	for _, installation := range d.manifest.Installations {
		if installation.External == nil && d.findBundle(installation) == nil {
			return false
		}
	}
	return true
}

// getWorkingDirectory returns the folder that the paths of the person start from.
func getWorkingDirectory() string {
	workingDirectory, err := os.Getwd()
	if err != nil {
		return ""
	}
	return workingDirectory
}
