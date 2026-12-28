package editor

import (
	"maps"
	"slices"

	"github.com/sntns/nemo/next/pkg/engine"
	"github.com/sntns/nemo/next/pkg/manifest"
)

// reviewInstallationParameters returns the parameters that an installation has for itself.
func (d *draft) reviewInstallationParameters(installation manifest.Installation) []reviewLine {
	bundleInfo := d.findBundle(installation)
	var lines []reviewLine
	for _, parameterName := range slices.Sorted(maps.Keys(installation.Parameters)) {
		line := reviewLine{
			step:         stepParameters,
			label:        parameterName,
			value:        formatParameterValue(installation.Parameters[parameterName], d.isInstallationSecret(installation, parameterName)),
			installation: installation.Name,
			indent:       1,
			question:     &question{kind: questionParameter, name: parameterName, installation: installation.Name},
		}
		if bundleInfo != nil && !isDeclared(bundleInfo.Parameters, parameterName) {
			line.value = "its bundle does not declare it"
			line.isIncomplete = true // nemo up refuses it
		}
		lines = append(lines, line)
	}
	return lines
}

// reviewInstallationCredentials returns the credentials that an installation has for itself.
func (d *draft) reviewInstallationCredentials(installation manifest.Installation) []reviewLine {
	bundleInfo := d.findBundle(installation)
	var lines []reviewLine
	for _, credential := range installation.Credentials {
		line := reviewLine{
			step:         stepCredentials,
			label:        credential.Name,
			value:        formatSource(credential.Source),
			installation: installation.Name,
			indent:       1,
			question:     &question{kind: questionCredential, name: credential.Name, installation: installation.Name},
		}
		if bundleInfo != nil && !isDeclared(listInstallationCredentials(installation, bundleInfo), credential.Name) {
			line.value = "its bundle does not declare it"
			line.isIncomplete = true // nemo up refuses it
		}
		lines = append(lines, line)
	}
	return lines
}

func isDeclared(bundleValues []engine.BundleValue, inputName string) bool {
	return slices.ContainsFunc(bundleValues, func(bundleValue engine.BundleValue) bool { return bundleValue.Name == inputName })
}
