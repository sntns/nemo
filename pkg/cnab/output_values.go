package cnab

import (
	"fmt"

	"github.com/compose-spec/compose-go/v2/template"
)

// OutputsExtension has the text of each output of a bundle that nemo built. Its
// installer replaces the variables of the text, and writes it as the output.
var OutputsExtension = Extension[OutputValues]{
	Key:    "io.nemo.outputs",
	Schema: "io.nemo.outputs.schema.json",
}

// OutputValues is the content of OutputsExtension. The key is the name of the
// output.
type OutputValues map[string]OutputValue

// OutputValue is the text of an output, such as https://${DOMAIN}.
type OutputValue struct {
	Value string `json:"value"`
}

// RenderOutput returns the text of an output. Its variables are replaced as in a
// compose document, with the values that lookupVariable gives.
func (b ExtendedBundle) RenderOutput(outputName string, lookupVariable func(variableName string) (string, bool)) (string, error) {
	if b.OutputValues == nil {
		return "", fmt.Errorf("output %s: the bundle has no value for its outputs", outputName)
	}
	outputValue, ok := (*b.OutputValues)[outputName]
	if !ok {
		return "", fmt.Errorf("output %s: the bundle has no such output", outputName)
	}
	text, err := template.Substitute(outputValue.Value, lookupVariable)
	if err != nil {
		return "", fmt.Errorf("output %s: %w", outputName, err)
	}
	return text, nil
}
