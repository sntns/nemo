package inputs

import (
	"encoding/base64"
	"maps"
	"slices"

	"github.com/sntns/nemo/next/internal/load"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/manifest"
	"github.com/sntns/nemo/next/pkg/plan"
	"github.com/sntns/nemo/next/pkg/records"
)

// RestoreInstallation returns an installation as its last install or upgrade left it,
// for an uninstall or for an action of the bundle's own. A parameter that an install
// takes has its recorded value. The manifest gives the others, and those whose value
// is not recorded: the secrets, and those that the bundle requires since. What comes
// with the command wins.
func (r Resolver) RestoreInstallation(stackRecords *records.StackRecords, installationName string, bundle load.RenderedBundle) (load.Installation, error) {
	document := bundle.Document
	recordedInstallation := stackRecords.Installations[installationName]
	recordedParameters := recordedInstallation.Inputs.Parameters
	manifestInstallation := r.CallerInputs.MergeIntoInstallation(r.Manifest, installationName)

	parameters := map[string]manifest.Value{}
	for parameterName, givenValue := range manifestInstallation.Parameters {
		parameter := document.Parameters[parameterName]
		recordedParameter, isRecorded := recordedParameters[parameterName]
		isTakenByInstall := isAppliedTo(parameter.ApplyTo, string(plan.ActionInstall)) || isAppliedTo(parameter.ApplyTo, string(plan.ActionUpgrade))
		isSecret := document.IsSensitiveParameter(parameterName) || (isRecorded && recordedParameter.Value == nil)
		isRequiredSince := parameter.Required && !isRecorded
		if !isTakenByInstall || isSecret || isRequiredSince {
			parameters[parameterName] = givenValue
		}
	}

	recordedReservedParameters := map[string]string{}
	for _, parameterName := range slices.Sorted(maps.Keys(recordedParameters)) {
		recordedParameter := recordedParameters[parameterName]
		if recordedParameter.Value == nil {
			continue
		}
		text := string(*recordedParameter.Value)
		if bundle.IsReservedInput(parameterName) {
			recordedReservedParameters[parameterName] = text
			continue
		}
		// ResolveInputs encodes it again.
		definition := document.Definitions[document.Parameters[parameterName].Definition]
		if definition != nil && definition.ContentEncoding == "base64" {
			content, err := base64.StdEncoding.DecodeString(text)
			if err != nil {
				return load.Installation{}, errdefs.Errorf(errdefs.ErrIntegrity, "installation %s: the recorded value of parameter %s is not valid base64: %w", installationName, parameterName, err)
			}
			text = string(content)
		}
		parameters[parameterName] = manifest.NewLiteralValue(text)
	}
	maps.Copy(parameters, r.CallerInputs.Parameters)

	manifestInstallation.Parameters = parameters
	bundle.DeployedImages = recordedInstallation.DeployedImages()
	return load.Installation{
		ManifestInstallation:       manifestInstallation,
		Bundle:                     bundle,
		Dependencies:               recordedInstallation.Dependencies,
		RecordedReservedParameters: recordedReservedParameters,
	}, nil
}
