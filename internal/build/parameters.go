package build

import (
	"maps"
	"slices"
	"strings"

	"github.com/cnabio/cnab-go/bundle"
	"github.com/cnabio/cnab-go/bundle/definition"
	"github.com/compose-spec/compose-go/v2/types"

	"github.com/sntns/nemo/pkg/cnab"
	"github.com/sntns/nemo/pkg/errdefs"
)

const reservedParameterPrefix = "nemo-"

// addParameters adds a parameter for each variable of the documents and of the
// outputs, and for each config that is read from one.
func (b *bundleBuilder) addParameters(documents []cnab.ComposeDocument, outputs map[string]output, project *types.Project) {
	variables := map[string]*variable{}
	for _, document := range documents {
		collectVariables(document.Config, variables)
	}
	for _, output := range outputs {
		if output.Value != nil {
			collectVariables(*output.Value, variables)
		}
	}
	for _, config := range project.Configs {
		if config.Environment != "" && variables[config.Environment] == nil {
			variables[config.Environment] = &variable{defaultValues: map[string]bool{}}
		}
	}

	secretNames := map[string]string{}
	for _, secretName := range slices.Sorted(maps.Keys(project.Secrets)) {
		secretNames[project.Secrets[secretName].Environment] = secretName
	}

	for _, variableName := range slices.Sorted(maps.Keys(variables)) {
		place := "variable " + variableName
		// gill never puts a credential in the compose project: the variable would be empty.
		if secretName, ok := secretNames[variableName]; ok {
			b.problems = append(b.problems, errdefs.NewErrorDiagnostic(place, errdefs.ErrInvalid, "secret %s reads it, so it is a credential, which only reaches the services as a file: read the file of the secret instead", secretName))
			continue
		}
		parameterName := convertToParameterName(variableName)
		if strings.HasPrefix(parameterName, reservedParameterPrefix) {
			b.problems = append(b.problems, errdefs.NewErrorDiagnostic(place, errdefs.ErrInvalid, "names that start with NEMO_ are reserved for nemo"))
			continue
		}
		otherParameter, ok := b.bundle.Parameters[parameterName]
		if ok {
			b.problems = append(b.problems, errdefs.NewErrorDiagnostic(place, errdefs.ErrInvalid, "variable %s already has the parameter name %s", otherParameter.Destination.EnvironmentVariable, parameterName))
			continue
		}

		parameterDefinition := &definition.Schema{Type: "string"}
		defaultValues := slices.Sorted(maps.Keys(variables[variableName].defaultValues))
		if len(defaultValues) > 1 {
			b.problems = append(b.problems, errdefs.NewErrorDiagnostic(place, errdefs.ErrInvalid, "several default values, but a parameter can only have one: %s", strings.Join(defaultValues, ", ")))
		}
		// A default that reads another variable is no default of a parameter: gill
		// works it out.
		if len(defaultValues) == 1 && !strings.Contains(defaultValues[0], "$") {
			parameterDefinition.Default = defaultValues[0]
		}
		b.bundle.Definitions[parameterName] = parameterDefinition
		b.bundle.Parameters[parameterName] = bundle.Parameter{
			Definition:  parameterName,
			Destination: &bundle.Location{EnvironmentVariable: variableName},
			Required:    variables[variableName].isRequired,
		}
	}
}

// convertToParameterName returns the parameter of a variable: gateway-host for
// GATEWAY_HOST.
func convertToParameterName(variableName string) string {
	return strings.ToLower(strings.ReplaceAll(variableName, "_", "-"))
}
