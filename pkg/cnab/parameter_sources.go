package cnab

import "encoding/json"

// ParameterSourcesExtension says which output each parameter takes its value
// from, if it is not given one (cnab-spec 810, Parameter Sources).
var ParameterSourcesExtension = Extension[ParameterSources]{
	Key:       "io.cnab.parameter-sources",
	Shorthand: "parameter-sources",
	Schema:    "io.cnab.parameter-sources.schema.json",
}

const (
	// SourceOutput is the type of a source that is an output of the last runs of
	// the installation itself.
	SourceOutput = "output"
	// SourceDependencyOutput is the type of a source that is an output of a
	// dependency. It is not in the specification: Porter added it.
	SourceDependencyOutput = "dependencies.output"
)

// ParameterSources is the content of ParameterSourcesExtension. The key is the
// name of the parameter.
type ParameterSources map[string]ParameterSource

// ParameterSource has the sources of one parameter.
type ParameterSource struct {
	// Priority has the types of the sources, the first to try first.
	Priority []string `json:"priority"`
	// Sources has the sources, by their type.
	Sources map[string]json.RawMessage `json:"sources"`
}

// FindOutput returns the output of the installation itself that the parameter takes
// its value from. It returns false if there is none.
func (source ParameterSource) FindOutput() (outputName string, ok bool) {
	for _, sourceType := range source.Priority {
		if sourceType != SourceOutput {
			continue
		}
		var output struct {
			Name string `json:"name"`
		}
		if err := json.Unmarshal(source.Sources[sourceType], &output); err != nil {
			continue
		}
		if output.Name != "" {
			return output.Name, true
		}
	}
	return "", false
}

// FindDependencyOutput returns the output of a dependency that the parameter takes
// its value from, and the key of this dependency in Dependencies.Requires. It
// returns false if there is none.
func (source ParameterSource) FindDependencyOutput() (dependencyName, outputName string, ok bool) {
	for _, sourceType := range source.Priority {
		if sourceType != SourceDependencyOutput {
			continue
		}
		var output struct {
			Dependency string `json:"dependency"`
			Name       string `json:"name"`
		}
		if err := json.Unmarshal(source.Sources[sourceType], &output); err != nil {
			continue
		}
		if output.Dependency != "" && output.Name != "" {
			return output.Dependency, output.Name, true
		}
	}
	return "", "", false
}

// HasParameterSource reports whether the parameter takes its value from an output when it
// is not given one.
func (b ExtendedBundle) HasParameterSource(parameterName string) bool {
	if b.ParameterSources == nil {
		return false
	}
	_, ok := (*b.ParameterSources)[parameterName]
	return ok
}
