package inputs

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/sntns/nemo/next/pkg/cnab"
)

var leadingZerosPattern = regexp.MustCompile(`^-?0[0-9]+(\.[0-9]+)?$`)

// convertParameterValue converts the text of a parameter to the type that its bundle
// declares, checks it against its definition, and writes it as CNAB says (cnab-spec
// 103). If the value is hidden, the error does not show it.
func convertParameterValue(document cnab.ExtendedBundle, parameterName, text string, isHidden bool) (string, error) {
	definition := document.Definitions[document.Parameters[parameterName].Definition]
	typeName, hasSingleType, _ := definition.GetType() //nolint:errcheck // no error but that it is not single
	// A file, or the output of a command, ends with a line feed.
	if hasSingleType && typeName != "string" {
		text = strings.TrimSpace(text)
	}

	var candidateValues []any
	if hasSingleType {
		value, err := definition.ConvertValue(text)
		// ConvertValue reads 0755 as 755, and JSON does not have it.
		isNumber := typeName == "integer" || typeName == "number"
		isValid := err == nil && (!isNumber || json.Valid([]byte(text)))
		if !isValid && isHidden {
			return "", fmt.Errorf("value is not of type %s", typeName)
		}
		if !isValid && isNumber && leadingZerosPattern.MatchString(text) {
			return "", fmt.Errorf("%q is not of type %s: a number cannot have leading zeros", text, typeName)
		}
		if !isValid {
			return "", fmt.Errorf("%q is not of type %s", text, typeName)
		}
		candidateValues = append(candidateValues, value)
	} else {
		// A definition of several types, or of none, takes the text, or the JSON that
		// the text is.
		candidateValues = append(candidateValues, text)
		if json.Valid([]byte(text)) {
			candidateValues = append(candidateValues, json.RawMessage(text))
		}
	}

	var validationError error
	for _, value := range candidateValues {
		validationError = document.ValidateParameterValue(parameterName, value)
		if validationError != nil {
			continue
		}
		return cnab.FormatParameterValue(parameterName, value)
	}
	if isHidden {
		return "", errors.New("value does not match the definition of the parameter")
	}

	// The reasons of the JSON schema are on one line, without the address of the
	// schema.
	var reasons []string
	for _, line := range strings.Split(validationError.Error(), "\n") {
		if strings.HasPrefix(line, "jsonschema validation failed") {
			continue
		}
		reason := strings.TrimPrefix(strings.TrimSpace(line), "- ")
		reason = strings.TrimPrefix(reason, "at '': ")
		reasons = append(reasons, reason)
	}
	return "", errors.New(strings.Join(reasons, "; "))
}
