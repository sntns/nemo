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

// reviewKeptInstallationSettings returns the settings of an installation that the editor
// keeps as they are.
func (d *draft) reviewKeptInstallationSettings(installation manifest.Installation) []reviewLine {
	var lines []reviewLine
	addLine := func(label, value string) {
		lines = append(lines, reviewLine{step: stepBundles, label: label, value: value, indent: 2})
	}
	// nemo up refuses what the bundle does not declare.
	addInput := func(label, value string, isDeclared bool) {
		if !isDeclared {
			value = "its bundle does not declare it"
		}
		lines = append(lines, reviewLine{step: stepBundles, label: label, value: value, indent: 2, isIncomplete: !isDeclared})
	}
	bundleInfo := d.findBundle(installation)
	isDeclared := func(bundleValues []engine.BundleValue, inputName string) bool {
		return slices.ContainsFunc(bundleValues, func(bundleValue engine.BundleValue) bool { return bundleValue.Name == inputName })
	}

	if installation.Bundle.Digest != "" {
		addLine("digest", installation.Bundle.Digest)
	}
	for _, parameterName := range slices.Sorted(maps.Keys(installation.Parameters)) {
		value := formatParameterValue(installation.Parameters[parameterName], d.isInstallationSecret(installation, parameterName))
		addInput("parameter "+parameterName, value, bundleInfo == nil || isDeclared(bundleInfo.Parameters, parameterName))
	}
	for _, credential := range installation.Credentials {
		addInput("credential "+credential.Name, formatSource(credential.Source), bundleInfo == nil || isDeclared(bundleInfo.Credentials, credential.Name))
	}
	if len(installation.Sensitive) > 0 {
		addLine("sensitive", strings.Join(installation.Sensitive, ", "))
	}
	if installation.Override != "" {
		addLine("override", fmt.Sprintf("a compose document of %d lines", countLines(installation.Override)))
	}
	for _, alias := range slices.Sorted(maps.Keys(installation.Dependencies)) {
		isRequired := bundleInfo == nil || slices.ContainsFunc(bundleInfo.Dependencies, func(dependency engine.BundleDependency) bool { return dependency.Alias == alias })
		addInput("dependency "+alias, installation.Dependencies[alias], isRequired)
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
