package cnab

import (
	"encoding/json"
	"fmt"
)

// FormatParameterValue returns the text that the installer is given for the
// value of a parameter: a string as it is, any other value as JSON, and an empty
// text for no value (cnab-spec 103, Setting Parameter Values).
func FormatParameterValue(parameterName string, value any) (string, error) {
	if value == nil {
		return "", nil
	}
	text, ok := value.(string)
	if ok {
		return text, nil
	}
	valueJSON, err := json.Marshal(value)
	if err != nil {
		return "", fmt.Errorf("parameter %s: the value cannot be written as JSON: %w", parameterName, err)
	}
	return string(valueJSON), nil
}
