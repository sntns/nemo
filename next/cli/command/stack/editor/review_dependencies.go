package editor

import (
	"path"
	"strings"

	"github.com/sntns/nemo/next/pkg/engine"
	"github.com/sntns/nemo/next/pkg/manifest"
)

// reviewDependencies returns the dependencies of an installation that nemo up refuses: no
// installation of the stack provides them, or several do, or not in the right version.
func (d *draft) reviewDependencies(installation manifest.Installation) []reviewLine {
	bundleInfo := d.findBundle(installation)
	if bundleInfo == nil {
		return nil
	}
	var lines []reviewLine
	addError := func(text string) {
		lines = append(lines, reviewLine{step: stepBundles, label: text, indent: 2, isIncomplete: true, isError: true})
	}
	for _, dependency := range bundleInfo.Dependencies {
		providers := d.listProviders(dependency)
		if providerName, isGiven := installation.Dependencies[dependency.Alias]; isGiven {
			providers = []string{providerName}
		}
		if len(providers) == 0 {
			addError("needs " + dependency.Bundle + ", which the stack does not install")
		}
		if len(providers) > 1 {
			addError("needs one of " + strings.Join(providers, ", ") + ": say which one in dependencies, in the manifest")
		}
		if len(providers) == 1 {
			provider, _ := d.manifest.FindInstallation(providers[0])
			providerInfo := d.findBundle(provider)
			if providerInfo == nil {
				continue
			}
			if err := dependency.CheckVersion(providerInfo.Version); err != nil {
				addError("cannot use " + providers[0] + ": " + err.Error())
			}
		}
	}
	return lines
}

// listProviders returns the installations of the bundle that a dependency requires, or else
// the one that has the name of this bundle, as nemo up does.
func (d *draft) listProviders(dependency engine.BundleDependency) []string {
	requiredAddress, err := manifest.ParseAddress(dependency.Bundle)
	if err != nil {
		return nil
	}
	var providers []string
	for _, installation := range d.manifest.Installations {
		address := d.getBundleAddress(installation)
		if installation.External != nil {
			address = installation.External.Repository
		}
		installedAddress, err := manifest.ParseAddress(address)
		if err == nil && installedAddress.Repository() == requiredAddress.Repository() {
			providers = append(providers, installation.Name)
		}
	}
	if len(providers) > 0 {
		return providers
	}
	bundleName := path.Base(requiredAddress.Repository())
	if _, isListed := d.manifest.FindInstallation(bundleName); isListed {
		return []string{bundleName}
	}
	return nil
}
