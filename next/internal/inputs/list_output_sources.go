package inputs

import (
	"github.com/sntns/nemo/next/pkg/cnab"
	"github.com/sntns/nemo/next/pkg/manifest"
)

// ListOutputSources maps the parameters of an action whose value is an output of their
// own bundle to that output. A parameter that the installation is given is not in it.
func ListOutputSources(document cnab.ExtendedBundle, installation manifest.Installation, action string) map[string]string {
	outputSources := map[string]string{}
	if document.ParameterSources == nil {
		return outputSources
	}
	for parameterName, parameterSource := range *document.ParameterSources {
		outputName, isOwnOutput := parameterSource.FindOutput()
		if !isOwnOutput {
			continue
		}
		_, isGiven := installation.Parameters[parameterName]
		if isGiven {
			continue
		}
		if isAppliedTo(document.Parameters[parameterName].ApplyTo, action) {
			outputSources[parameterName] = outputName
		}
	}
	return outputSources
}
