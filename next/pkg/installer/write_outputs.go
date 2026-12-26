package installer

import (
	"errors"
	"fmt"
	"maps"
	"slices"
)

// writeOutputs writes the outputs of the action. The bundle has a text for each
// output, in which the parameters are replaced as in the compose document.
func (operation Operation) writeOutputs() error {
	variables, err := operation.buildVariables()
	if err != nil {
		return err
	}
	lookupVariable := func(variableName string) (string, bool) {
		value, ok := variables[variableName]
		return value, ok
	}

	var errs []error
	for _, outputName := range slices.Sorted(maps.Keys(operation.Bundle.Outputs)) {
		output := operation.Bundle.Outputs[outputName]
		if !output.AppliesTo(operation.Action) {
			continue
		}
		value, err := operation.Bundle.RenderOutput(outputName, lookupVariable)
		if err != nil {
			errs = append(errs, fmt.Errorf("writing output %s: %w", outputName, err))
			continue
		}
		if err := operation.container.WriteFile(output.Path, []byte(value)); err != nil {
			errs = append(errs, fmt.Errorf("writing output %s: %w", outputName, err))
		}
	}
	return errors.Join(errs...)
}
