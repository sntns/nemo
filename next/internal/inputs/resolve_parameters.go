package inputs

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"github.com/sntns/nemo/next/internal/load"
	"github.com/sntns/nemo/next/pkg/cnab"
	"github.com/sntns/nemo/next/pkg/contract"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/plan"
	"github.com/sntns/nemo/next/pkg/records"
	"github.com/sntns/nemo/next/pkg/target"
)

// parameterValue is the value of a parameter, and where it comes from.
type parameterValue struct {
	text string
	// hasValue is true if something gives a value, the default of the bundle included.
	hasValue bool
	version  string
	// isDefault is true for the default of the bundle.
	isDefault bool
	// isFromSource is true if the manifest names the source of the value, and does
	// not show the value.
	isFromSource bool
	// isOutput is true for an output of a bundle. It is a secret, whatever the bundle
	// says of the parameter.
	isOutput bool
	// dependencyName is the other installation whose output is the value.
	dependencyName string
}

// resolveParameters finds the parameters that the action takes, and what the records
// keep of each.
func (r Resolver) resolveParameters(stackRecords *records.StackRecords, resolvedInputs *ResolvedInputs, previousParameters map[string]records.InputValue) errdefs.Diagnostics {
	document := resolvedInputs.Bundle.Document
	installationName := resolvedInputs.ManifestInstallation.Name
	var problems errdefs.Diagnostics
	for _, parameterName := range slices.Sorted(maps.Keys(document.Parameters)) {
		parameter := document.Parameters[parameterName]
		if !isAppliedTo(parameter.ApplyTo, resolvedInputs.Action) {
			// The records keep the parameters that only the install takes.
			previousParameter, isRecorded := previousParameters[parameterName]
			if isRecorded && resolvedInputs.Action == string(plan.ActionUpgrade) {
				resolvedInputs.RecordedInputs.Parameters[parameterName] = previousParameter
			}
			continue
		}
		// The logins are read when the run starts.
		if parameterName == contract.ParameterRegistryAuth && resolvedInputs.Bundle.IsReservedInput(parameterName) {
			continue
		}

		value, err := r.findParameterValue(stackRecords, *resolvedInputs, parameterName)
		isDependencyOutput := value.dependencyName != ""
		if isDependencyOutput {
			resolvedInputs.DependencySources[parameterName] = value.dependencyName
		}
		if err != nil {
			problems = append(problems, errdefs.NewErrorDiagnostic(installationName, errdefs.ErrInvalid, "parameter %s: %v", parameterName, err))
			continue
		}
		if !value.hasValue {
			if isDependencyOutput {
				resolvedInputs.UnknownParameters = append(resolvedInputs.UnknownParameters, parameterName)
			} else if parameter.Required {
				problems = append(problems, errdefs.NewErrorDiagnostic(installationName, errdefs.ErrInvalid, "parameter %s is required but was not provided", parameterName))
			}
			continue
		}

		isSecret := value.isOutput || document.IsSensitiveParameter(parameterName) || slices.Contains(resolvedInputs.ManifestInstallation.Sensitive, parameterName)
		text := value.text
		// The default was checked when the bundle was read.
		if !value.isDefault {
			isHidden := isSecret || value.isFromSource
			text, err = convertParameterValue(document, parameterName, value.text, isHidden)
			if err != nil && isDependencyOutput {
				resolvedInputs.UnknownParameters = append(resolvedInputs.UnknownParameters, parameterName)
				resolvedInputs.InvalidOutputs[parameterName] = err.Error()
				continue
			}
			if err != nil {
				problems = append(problems, errdefs.NewErrorDiagnostic(installationName, errdefs.ErrInvalid, "parameter %s: %v", parameterName, err))
				continue
			}
		}

		if isSecret {
			resolvedInputs.SecretParameters[parameterName] = Secret{value: []byte(text)}
			resolvedInputs.RecordedInputs.Parameters[parameterName] = records.NewSensitiveInput([]byte(text), value.version, previousParameters[parameterName])
			continue
		}
		resolvedInputs.Parameters[parameterName] = text
		resolvedInputs.RecordedInputs.Parameters[parameterName] = records.NewPlainInput(text)
	}
	return problems
}

// findParameterValue finds who gives a parameter: nemo itself, the manifest or the
// command, an output of the bundle's own, an output of a dependency, or the default
// of the bundle.
func (r Resolver) findParameterValue(stackRecords *records.StackRecords, resolvedInputs ResolvedInputs, parameterName string) (parameterValue, error) {
	if resolvedInputs.Bundle.IsReservedInput(parameterName) {
		text, err := r.readReservedParameter(resolvedInputs.Installation, parameterName)
		if err != nil {
			return parameterValue{}, err
		}
		isWithoutOverride := parameterName == contract.ParameterOverride && text == ""
		return parameterValue{
			text:     text,
			hasValue: !isWithoutOverride,
		}, nil
	}

	document := resolvedInputs.Bundle.Document
	definition := document.Definitions[document.Parameters[parameterName].Definition]
	isBase64 := definition.ContentEncoding == "base64"

	givenValue, isGiven := resolvedInputs.ManifestInstallation.Parameters[parameterName]
	if isGiven {
		text := givenValue.Literal
		if givenValue.Source != nil {
			var err error
			text, err = r.Sources.Resolve(givenValue.Source.Key, givenValue.Source.Value)
			if err != nil {
				return parameterValue{}, err
			}
		}
		// The manifest gives the file itself.
		if isBase64 {
			text = base64.StdEncoding.EncodeToString([]byte(text))
		}
		return parameterValue{
			text:         text,
			hasValue:     true,
			version:      givenValue.Version,
			isFromSource: givenValue.Source != nil,
		}, nil
	}

	outputName, isOwnOutput := resolvedInputs.OutputSources[parameterName]
	if isOwnOutput {
		output, isRecorded, err := r.readOutput(stackRecords, resolvedInputs.ManifestInstallation.Name, outputName)
		if err != nil {
			return parameterValue{}, err
		}
		text := string(output)
		if isBase64 {
			text = base64.StdEncoding.EncodeToString(output)
		}
		return parameterValue{
			text:     text,
			hasValue: isRecorded,
			isOutput: true,
		}, nil
	}

	if document.ParameterSources != nil {
		parameterSource := (*document.ParameterSources)[parameterName]
		alias, outputName, isDependencyOutput := parameterSource.FindDependencyOutput()
		if isDependencyOutput {
			dependencyName, isBound := resolvedInputs.Dependencies[alias]
			if !isBound {
				return parameterValue{}, fmt.Errorf("dependency %s is not bound to an installation", alias)
			}
			output, isRecorded, err := r.readOutput(stackRecords, dependencyName, outputName)
			if err != nil {
				return parameterValue{dependencyName: dependencyName}, err
			}
			text := string(output)
			if isBase64 {
				text = base64.StdEncoding.EncodeToString(output)
			}
			return parameterValue{
				text:           text,
				hasValue:       isRecorded,
				isOutput:       true,
				dependencyName: dependencyName,
			}, nil
		}
	}

	if definition.Default == nil {
		return parameterValue{}, nil
	}
	// A default in base64 is encoded already.
	defaultText, err := cnab.FormatParameterValue(parameterName, definition.Default)
	if err != nil {
		return parameterValue{}, err
	}
	return parameterValue{
		text:      defaultText,
		hasValue:  true,
		isDefault: true,
	}, nil
}

// readReservedParameter returns one of nemo's own parameters: as the last run had it,
// or else as the manifest says.
func (r Resolver) readReservedParameter(installation load.Installation, parameterName string) (string, error) {
	recordedText, isRecorded := installation.RecordedReservedParameters[parameterName]
	if isRecorded {
		return recordedText, nil
	}
	switch parameterName {
	case contract.ParameterOrchestrator:
		return r.Manifest.Target.Orchestrator, nil
	case contract.ParameterOverride:
		return installation.Bundle.Override, nil
	case contract.ParameterNetworks:
		networks := map[string]contract.Network{}
		for networkKey, network := range r.Manifest.Networks {
			// The other settings are not for gill: they do not change its input.
			if network.Name != "" || network.External != nil {
				networks[networkKey] = contract.Network{
					Name:     network.Name,
					External: network.External,
				}
			}
		}
		networksJSON, err := json.Marshal(networks)
		return string(networksJSON), err
	case contract.ParameterVolumes:
		volumes := map[string]contract.Volume{}
		for volumeName, volume := range r.Manifest.Volumes {
			volumes[volumeName] = contract.Volume{
				Name:     volume.Name,
				External: volume.External,
				Driver:   volume.Driver,
				Options:  volume.Options,
				Labels:   volume.Labels,
			}
		}
		volumesJSON, err := json.Marshal(volumes)
		return string(volumesJSON), err
	case contract.ParameterVolumeTypes:
		// Without a type it is {}, and not null.
		volumeTypes := map[string]target.VolumeType{}
		maps.Copy(volumeTypes, r.Manifest.Target.Volumes)
		volumeTypesJSON, err := json.Marshal(volumeTypes)
		return string(volumeTypesJSON), err
	}
	// IsReservedInput is also true for the name of nemo's own credential,
	// nemo-credentials. A bundle that declares a parameter of this name gets null.
	return "null", nil
}
