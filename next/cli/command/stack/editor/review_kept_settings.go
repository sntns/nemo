package editor

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/sntns/nemo/next/pkg/engine"
	"github.com/sntns/nemo/next/pkg/manifest"
)

// reviewKeptSettings returns the settings of the stack that the editor keeps as they are: a
// person changes them in the manifest. TestReviewShowsEveryField fails if a new field of the
// manifest is in no line.
func (d *draft) reviewKeptSettings() []reviewLine {
	var lines []reviewLine
	addLine := func(label, value string) {
		lines = append(lines, reviewLine{step: stepReview, label: label, value: value, indent: 1})
	}

	manifestTarget := d.manifest.Target
	if manifestTarget.TLS != nil {
		addLine("target.tls", formatTLS(*manifestTarget.TLS))
	}
	if manifestTarget.Socket != "" {
		addLine("target.socket", manifestTarget.Socket)
	}
	for _, orchestratorName := range slices.Sorted(maps.Keys(manifestTarget.Settings)) {
		if orchestratorName != kubernetesName {
			addLine("target."+orchestratorName, "settings of the orchestrator")
		}
	}
	if keptKeys := d.listKeptKubernetesKeys(); len(keptKeys) > 0 {
		addLine("target."+kubernetesName, strings.Join(keptKeys, ", "))
	}
	if d.manifest.Records != "" {
		addLine("records", d.manifest.Records)
	}
	if d.manifest.History != 0 {
		addLine("history", fmt.Sprintf("%d runs", d.manifest.History))
	}
	if d.manifest.Installer.Driver != "" {
		addLine("installer.driver", d.manifest.Installer.Driver)
	}
	if d.manifest.Installer.Deadline != 0 {
		addLine("installer.deadline", d.manifest.Installer.Deadline.String())
	}
	for _, driverName := range slices.Sorted(maps.Keys(d.manifest.Installer.Settings)) {
		addLine("installer."+driverName, "settings of the driver")
	}
	if len(d.manifest.Networks) > 0 {
		addLine("networks", strings.Join(slices.Sorted(maps.Keys(d.manifest.Networks)), ", "))
	}
	if len(d.manifest.Volumes) > 0 {
		addLine("volumes", strings.Join(slices.Sorted(maps.Keys(d.manifest.Volumes)), ", "))
	}

	if len(lines) == 0 {
		return nil
	}
	title := reviewLine{step: stepReview, label: "Kept as they are"}
	return append([]reviewLine{title}, lines...)
}

// reviewKeptInstallationSettings returns the other settings of an installation that the
// editor keeps as they are.
func (d *draft) reviewKeptInstallationSettings(installation manifest.Installation) []reviewLine {
	var lines []reviewLine
	addLine := func(label, value string) {
		lines = append(lines, reviewLine{step: stepBundles, label: label, value: value, indent: 2})
	}

	if installation.Bundle.Digest != "" {
		addLine("digest", installation.Bundle.Digest)
	}
	if len(installation.Sensitive) > 0 {
		addLine("sensitive", strings.Join(installation.Sensitive, ", "))
	}
	bundleInfo := d.findBundle(installation)
	for _, alias := range slices.Sorted(maps.Keys(installation.Dependencies)) {
		line := reviewLine{
			step:   stepBundles,
			label:  "dependency " + alias,
			value:  installation.Dependencies[alias],
			indent: 2,
		}
		isRequired := bundleInfo == nil || slices.ContainsFunc(bundleInfo.Dependencies, func(dependency engine.BundleDependency) bool { return dependency.Alias == alias })
		if !isRequired {
			line.value = "its bundle does not declare it"
			line.isIncomplete = true // nemo up refuses it
		}
		lines = append(lines, line)
	}
	if installation.External != nil {
		for _, outputName := range slices.Sorted(maps.Keys(installation.External.Outputs)) {
			addLine("output "+outputName, formatSource(installation.External.Outputs[outputName]))
		}
	}
	return lines
}

// isInstallationSecret is true for a parameter of an installation that its bundle or the
// manifest says secret, and if its bundle is not read.
func (d *draft) isInstallationSecret(installation manifest.Installation, parameterName string) bool {
	if slices.Contains(installation.Sensitive, parameterName) {
		return true
	}
	bundleInfo := d.findBundle(installation)
	if bundleInfo == nil {
		return true
	}
	for _, bundleParameter := range bundleInfo.Parameters {
		if bundleParameter.Name == parameterName {
			return bundleParameter.Sensitive
		}
	}
	return true
}

func (d *draft) listKeptKubernetesKeys() []string {
	settings, err := d.readKubernetesSettings()
	if err != nil {
		return []string{err.Error()}
	}
	delete(settings, kubeconfigKey)
	delete(settings, kubeContextKey)
	return slices.Sorted(maps.Keys(settings))
}

func formatTLS(tls manifest.TLS) string {
	var files []string
	if tls.CA != nil {
		files = append(files, "ca "+formatSource(*tls.CA))
	}
	if tls.Cert != nil {
		files = append(files, "cert "+formatSource(*tls.Cert))
	}
	if tls.Key != nil {
		files = append(files, "key "+formatSource(*tls.Key))
	}
	return strings.Join(files, ", ")
}
