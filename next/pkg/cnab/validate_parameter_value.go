package cnab

import "fmt"

// ValidateParameterValue checks the value of a parameter against its definition.
// The error does not show the value of a sensitive parameter, nor of one that is
// read from an output: an output may be a secret even if the parameter does not
// say so.
func (b ExtendedBundle) ValidateParameterValue(parameterName string, value any) error {
	parameter, ok := b.Parameters[parameterName]
	if !ok {
		return fmt.Errorf("parameter %s is not declared by bundle %s", parameterName, b.Name)
	}
	schema, ok := b.Definitions[parameter.Definition]
	if !ok || schema == nil {
		return fmt.Errorf("parameter %s: definition %s not found", parameterName, parameter.Definition)
	}

	err := validateValue(parameterName, schema, value)
	if err != nil && (b.IsSensitiveParameter(parameterName) || b.HasParameterSource(parameterName)) {
		return fmt.Errorf("parameter %s: value does not match the definition of the parameter", parameterName)
	}
	return err
}
