package inputs

import (
	"maps"
	"slices"

	"github.com/sntns/nemo/next/internal/load"
	"github.com/sntns/nemo/next/pkg/cnab"
	"github.com/sntns/nemo/next/pkg/plan"
	"github.com/sntns/nemo/next/pkg/records"
)

// ListUnrecordedInputs returns the inputs that an action needs and whose value the
// records of the installation do not have: its credentials, its secret parameters,
// and those that only this action takes. A parameter whose value is an output, or
// that was left at its default, is not needed.
func ListUnrecordedInputs(bundle load.Bundle, recordedInputs records.Inputs, action string) plan.InputNames {
	document := bundle.Document
	var unrecordedInputs plan.InputNames
	for _, credentialName := range slices.Sorted(maps.Keys(document.Credentials)) {
		credential := document.Credentials[credentialName]
		if !isAppliedTo(credential.ApplyTo, action) {
			continue
		}
		_, isRecorded := recordedInputs.Credentials[credentialName]
		if credential.Required || isRecorded {
			unrecordedInputs.Credentials = append(unrecordedInputs.Credentials, credentialName)
		}
	}

	for _, parameterName := range slices.Sorted(maps.Keys(document.Parameters)) {
		parameter := document.Parameters[parameterName]
		if !isAppliedTo(parameter.ApplyTo, action) || bundle.IsReservedInput(parameterName) || document.HasParameterSource(parameterName) {
			continue
		}
		recordedParameter, isRecorded := recordedInputs.Parameters[parameterName]
		if recordedParameter.Value != nil {
			continue
		}

		definition := document.Definitions[parameter.Definition]
		if definition == nil || definition.Default == nil {
			if parameter.Required || isRecorded {
				unrecordedInputs.Parameters = append(unrecordedInputs.Parameters, parameterName)
			}
			continue
		}
		if !isRecorded {
			continue
		}
		// The records have the digest of a secret: that of the default says that nobody
		// gave the secret.
		defaultText, err := cnab.FormatParameterValue(parameterName, definition.Default)
		if err != nil {
			// The default cannot be compared: somebody may have given the secret.
			unrecordedInputs.Parameters = append(unrecordedInputs.Parameters, parameterName)
			continue
		}
		if recordedParameter.Equal(records.NewSensitiveInput([]byte(defaultText), "", recordedParameter)) {
			continue
		}
		unrecordedInputs.Parameters = append(unrecordedInputs.Parameters, parameterName)
	}
	return unrecordedInputs
}
