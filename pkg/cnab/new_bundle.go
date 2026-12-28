package cnab

import (
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/Masterminds/semver/v3"
	"github.com/cnabio/cnab-go/bundle"
	"github.com/cnabio/cnab-go/bundle/definition"
)

// supportedSchemaVersions are the versions of the bundle.json that nemo reads.
const supportedSchemaVersions = "1.0.0 || 1.1.0 || 1.2.0"

// UnmarshalBundle reads a bundle.json.
func UnmarshalBundle(bundleJSON []byte) (ExtendedBundle, error) {
	cnabBundle, err := bundle.Unmarshal(bundleJSON)
	if err != nil {
		return ExtendedBundle{}, fmt.Errorf("cannot decode bundle: %w", err)
	}
	return NewBundle(*cnabBundle)
}

// NewBundle checks a bundle, and reads its extensions. The checks are those of
// Bundle.Validate in cnab-go, but for the default values: see validateValue.
func NewBundle(cnabBundle bundle.Bundle) (ExtendedBundle, error) {
	if err := cnabBundle.SchemaVersion.Validate(); err != nil {
		return ExtendedBundle{}, fmt.Errorf("invalid bundle: bundle validation failed: %w", err)
	}
	if len(cnabBundle.InvocationImages) == 0 {
		return ExtendedBundle{}, errors.New("invalid bundle: at least one invocation image must be defined in the bundle")
	}
	if cnabBundle.Version == "latest" {
		return ExtendedBundle{}, errors.New("invalid bundle: 'latest' is not a valid bundle version")
	}

	// A required extension needs an entry in custom, even an empty one:
	// "io.cnab.docker": {} (cnab-spec 101, Required Extensions).
	isRequired := map[string]bool{}
	for _, requiredName := range cnabBundle.RequiredExtensions {
		_, ok := cnabBundle.Custom[requiredName]
		if !ok {
			return ExtendedBundle{}, fmt.Errorf("invalid bundle: required extension '%s' is not defined in the Custom section of the bundle", requiredName)
		}
		if isRequired[requiredName] {
			return ExtendedBundle{}, fmt.Errorf("invalid bundle: required extension '%s' is already declared", requiredName)
		}
		isRequired[requiredName] = true
	}

	for _, invocationImage := range cnabBundle.InvocationImages {
		if err := invocationImage.Validate(); err != nil {
			return ExtendedBundle{}, fmt.Errorf("invalid bundle: %w", err)
		}
	}

	for _, parameterName := range slices.Sorted(maps.Keys(cnabBundle.Parameters)) {
		parameter := cnabBundle.Parameters[parameterName]
		if err := validateDefaultValue(cnabBundle.Definitions, parameter.Definition); err != nil {
			return ExtendedBundle{}, fmt.Errorf("invalid bundle: validation failed for parameter %q: %w", parameterName, err)
		}
		if parameter.Destination == nil {
			return ExtendedBundle{}, fmt.Errorf("invalid bundle: validation failed for parameter %q: parameter destination must be provided", parameterName)
		}
		if err := parameter.Destination.Validate(); err != nil {
			return ExtendedBundle{}, fmt.Errorf("invalid bundle: validation failed for parameter %q: %w", parameterName, err)
		}
	}

	for _, credentialName := range slices.Sorted(maps.Keys(cnabBundle.Credentials)) {
		credential := cnabBundle.Credentials[credentialName]
		if err := credential.Validate(); err != nil {
			return ExtendedBundle{}, fmt.Errorf("invalid bundle: validation failed for credential %q: %w", credentialName, err)
		}
	}

	for _, outputName := range slices.Sorted(maps.Keys(cnabBundle.Outputs)) {
		output := cnabBundle.Outputs[outputName]
		if err := output.ValidatePath(); err != nil {
			return ExtendedBundle{}, fmt.Errorf("invalid bundle: validation failed for output %q: %w", outputName, err)
		}
		if err := validateDefaultValue(cnabBundle.Definitions, output.Definition); err != nil {
			return ExtendedBundle{}, fmt.Errorf("invalid bundle: validation failed for output %q: %w", outputName, err)
		}
	}

	supportedVersions, err := semver.NewConstraint(supportedSchemaVersions)
	if err != nil {
		return ExtendedBundle{}, fmt.Errorf("invalid supported version %s: %w", supportedSchemaVersions, err)
	}
	schemaVersion, err := semver.NewVersion(string(cnabBundle.SchemaVersion))
	if err != nil {
		return ExtendedBundle{}, fmt.Errorf("invalid bundle schema version %q: %w", cnabBundle.SchemaVersion, err)
	}
	if !supportedVersions.Check(schemaVersion) {
		return ExtendedBundle{}, fmt.Errorf("unsupported bundle schema version %s: supported versions are %s", cnabBundle.SchemaVersion, supportedSchemaVersions)
	}

	docker, dockerError := DockerExtension.read(cnabBundle)
	dependencies, dependenciesError := DependenciesExtension.read(cnabBundle)
	compose, composeError := ComposeExtension.read(cnabBundle)
	parameterSources, parameterSourcesError := ParameterSourcesExtension.read(cnabBundle)
	outputValues, outputValuesError := OutputsExtension.read(cnabBundle)
	extensionErrors := errors.Join(
		dockerError,
		dependenciesError,
		composeError,
		parameterSourcesError,
		outputValuesError,
	)
	if extensionErrors != nil {
		return ExtendedBundle{}, fmt.Errorf("invalid bundle: %w", extensionErrors)
	}

	return ExtendedBundle{
		Bundle:           cnabBundle,
		Docker:           docker,
		Dependencies:     dependencies,
		Compose:          compose,
		ParameterSources: parameterSources,
		OutputValues:     outputValues,
	}, nil
}

// validateDefaultValue checks that a definition exists, and its default value
// against it.
func validateDefaultValue(definitions definition.Definitions, definitionName string) error {
	if definitionName == "" {
		return errors.New("definition must be provided")
	}
	schema, ok := definitions[definitionName]
	if !ok || schema == nil {
		return fmt.Errorf("unable to find definition %s", definitionName)
	}
	if schema.Default == nil {
		return nil
	}
	if err := validateValue(definitionName, schema, schema.Default); err != nil {
		return fmt.Errorf("default value %v: %w", schema.Default, err)
	}
	return nil
}
