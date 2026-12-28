package bundle

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/cnabio/cnab-go/bundle/definition"

	"github.com/sntns/nemo/next/cli/command"
	"github.com/sntns/nemo/next/pkg/engine"
)

// formatBundleInfo returns the description of a bundle, then a table for each
// kind of thing that it declares.
func formatBundleInfo(info *engine.BundleInfo) string {
	sections := []string{
		formatDescription(info),
		formatParameters(info.Parameters),
		formatCredentials(info.Credentials),
		formatOutputs(info.Outputs),
		formatActions(info.Actions),
		formatDependencies(info.Dependencies),
		formatImages(info.Images),
	}
	sections = slices.DeleteFunc(sections, func(section string) bool { return section == "" })
	return strings.Join(sections, "\n")
}

func formatDescription(info *engine.BundleInfo) string {
	rows := [][]string{
		{"Name:", info.Name},
		{"Version:", info.Version},
	}
	if info.Description != "" {
		rows = append(rows, []string{"Description:", info.Description})
	}
	if info.Digest != "" {
		rows = append(rows, []string{"Digest:", info.Digest})
	}
	if info.Installer != "" {
		rows = append(rows, []string{"Installer:", info.Installer})
	}
	if len(info.VolumeTypes) > 0 {
		volumeTypes := slices.Sorted(maps.Values(info.VolumeTypes))
		rows = append(rows, []string{"Volume types:", strings.Join(slices.Compact(volumeTypes), ", ")})
	}
	return formatTable(rows)
}

func formatParameters(parameters []engine.BundleValue) string {
	rows := [][]string{{"PARAMETER", "TYPE", "REQUIRED", "DEFAULT", "ALLOWED", "ACTIONS", "DESCRIPTION"}}
	for _, parameter := range parameters {
		rows = append(rows, []string{
			parameter.Name,
			formatType(parameter.Schema),
			formatBool(parameter.Required),
			formatDefault(parameter),
			formatConstraints(parameter.Schema),
			formatApplyTo(parameter.ApplyTo),
			parameter.Description,
		})
	}
	return formatTableWithHeader(rows)
}

func formatCredentials(credentials []engine.BundleValue) string {
	rows := [][]string{{"CREDENTIAL", "REQUIRED", "ACTIONS", "DESCRIPTION"}}
	for _, credential := range credentials {
		rows = append(rows, []string{
			credential.Name,
			formatBool(credential.Required),
			formatApplyTo(credential.ApplyTo),
			credential.Description,
		})
	}
	return formatTableWithHeader(rows)
}

func formatOutputs(outputs []engine.BundleValue) string {
	rows := [][]string{{"OUTPUT", "TYPE", "SENSITIVE", "ACTIONS", "DESCRIPTION"}}
	for _, output := range outputs {
		rows = append(rows, []string{
			output.Name,
			formatType(output.Schema),
			formatBool(output.Sensitive),
			formatApplyTo(output.ApplyTo),
			output.Description,
		})
	}
	return formatTableWithHeader(rows)
}

func formatActions(actions []engine.BundleAction) string {
	rows := [][]string{{"ACTION", "MODIFIES", "STATELESS", "DESCRIPTION"}}
	for _, action := range actions {
		rows = append(rows, []string{
			action.Name,
			formatBool(action.Modifies),
			formatBool(action.Stateless),
			action.Description,
		})
	}
	return formatTableWithHeader(rows)
}

func formatDependencies(dependencies []engine.BundleDependency) string {
	rows := [][]string{{"DEPENDENCY", "BUNDLE", "VERSIONS"}}
	for _, dependency := range dependencies {
		rows = append(rows, []string{
			dependency.Alias,
			dependency.Bundle,
			strings.Join(dependency.Versions, ", "),
		})
	}
	return formatTableWithHeader(rows)
}

func formatImages(images []engine.BundleImage) string {
	rows := [][]string{{"IMAGE", "REFERENCE"}}
	for _, image := range images {
		rows = append(rows, []string{image.Name, image.Image})
	}
	return formatTableWithHeader(rows)
}

// formatTableWithHeader returns an empty string for a table that only has its
// header.
func formatTableWithHeader(rows [][]string) string {
	if len(rows) == 1 {
		return ""
	}
	return formatTable(rows)
}

// formatTable puts each cell on one line, because the author of the bundle may
// have written line breaks or tabs in it.
func formatTable(rows [][]string) string {
	for _, row := range rows {
		for i, cell := range row {
			row[i] = strings.Join(strings.Fields(cell), " ")
		}
	}
	return command.FormatTable(rows)
}

func formatBool(value bool) string {
	if value {
		return "yes"
	}
	return "no"
}

func formatApplyTo(actions []string) string {
	if len(actions) == 0 {
		return "all"
	}
	return strings.Join(actions, ", ")
}

// formatType returns the type of a value. CNAB declares a file as a string in
// base64.
func formatType(schema *definition.Schema) string {
	if schema == nil || schema.Type == nil {
		return "any"
	}
	if schema.ContentEncoding == "base64" {
		return "file"
	}
	if types, ok := schema.Type.([]any); ok {
		return formatValues(types)
	}
	return fmt.Sprint(schema.Type)
}

func formatDefault(parameter engine.BundleValue) string {
	if parameter.DefaultOutput != nil && parameter.DefaultOutput.Dependency != "" {
		return "output " + parameter.DefaultOutput.Output + " of " + parameter.DefaultOutput.Dependency
	}
	if parameter.DefaultOutput != nil {
		return "output " + parameter.DefaultOutput.Output
	}
	if parameter.Schema == nil || parameter.Schema.Default == nil {
		return ""
	}
	return formatValue(parameter.Schema.Default)
}

// formatConstraints returns what a schema requires of a value beyond its type:
// the values allowed, or keywords such as "minimum 1, maximum 10".
func formatConstraints(schema *definition.Schema) string {
	if schema == nil {
		return ""
	}
	if len(schema.Enum) > 0 {
		return formatValues(schema.Enum)
	}
	schemaJSON, err := json.Marshal(schema)
	if err != nil {
		return ""
	}
	var keywords map[string]any
	if err := json.Unmarshal(schemaJSON, &keywords); err != nil {
		return ""
	}
	constraints := []string{}
	for _, keyword := range slices.Sorted(maps.Keys(keywords)) {
		switch keyword {
		case "type", "default", "title", "description", "examples", "writeOnly", "readOnly", "contentEncoding", "$id", "$schema", "$comment":
			// These are not constraints, or have their own column.
		default:
			constraints = append(constraints, keyword+" "+formatValue(keywords[keyword]))
		}
	}
	return strings.Join(constraints, ", ")
}

func formatValues(values []any) string {
	formatted := make([]string, len(values))
	for i, value := range values {
		formatted[i] = formatValue(value)
	}
	return strings.Join(formatted, ", ")
}

func formatValue(value any) string {
	if text, ok := value.(string); ok {
		return text
	}
	data, err := json.Marshal(value)
	if err != nil {
		return fmt.Sprint(value)
	}
	return string(data)
}
