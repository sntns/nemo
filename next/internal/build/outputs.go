package build

import (
	"maps"
	"path"
	"regexp"
	"slices"

	"github.com/cnabio/cnab-go/bundle"
	"github.com/cnabio/cnab-go/bundle/definition"

	"github.com/sntns/nemo/next/pkg/cnab"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/status"
)

// outputNamePattern is what an output may be called: its name is that of a file too.
var outputNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// addOutputs adds the outputs, which gill writes at the end of an install and of
// an upgrade, and keeps their texts for it in io.nemo.outputs.
func (b *bundleBuilder) addOutputs(outputs map[string]output) {
	outputValues := cnab.OutputValues{}
	for _, outputName := range slices.Sorted(maps.Keys(outputs)) {
		place := MetadataKey + ".outputs." + outputName
		output := outputs[outputName]
		if !outputNamePattern.MatchString(outputName) {
			b.problems = append(b.problems, errdefs.NewErrorDiagnostic(place, errdefs.ErrInvalid, "invalid name: use lowercase letters, digits and -, starting with a letter or a digit"))
			continue
		}
		if outputName == status.Output {
			b.problems = append(b.problems, errdefs.NewErrorDiagnostic(place, errdefs.ErrInvalid, "reserved for the output of the action %s", status.Action))
			continue
		}
		if output.Value == nil {
			b.problems = append(b.problems, errdefs.NewErrorDiagnostic(place, errdefs.ErrInvalid, "value is required, but it can be empty"))
			continue
		}

		outputDefinition := &definition.Schema{Type: "string"}
		if output.Sensitive {
			outputDefinition.WriteOnly = &output.Sensitive
		}
		b.bundle.Definitions[formatOutputDefinitionName(outputName)] = outputDefinition
		b.bundle.Outputs[outputName] = bundle.Output{
			Definition:  formatOutputDefinitionName(outputName),
			Description: output.Description,
			ApplyTo:     []string{cnab.ActionInstall, cnab.ActionUpgrade},
			Path:        path.Join(cnab.OutputsDirectory, outputName),
		}
		outputValues[outputName] = cnab.OutputValue{Value: *output.Value}
	}

	if len(outputValues) == 0 {
		return
	}
	if err := cnab.OutputsExtension.Write(&b.bundle, outputValues); err != nil {
		b.problems = append(b.problems, errdefs.NewErrorDiagnostic(MetadataKey+".outputs", errdefs.ErrInvalid, "%v", err))
	}
}

// formatOutputDefinitionName returns the name of the definition of an output, which no
// parameter can have.
func formatOutputDefinitionName(outputName string) string {
	return "nemo-output-" + outputName
}
