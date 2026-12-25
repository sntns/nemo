package cnab_test

import (
	"encoding/json"
	"testing"

	"github.com/cnabio/cnab-go/bundle/definition"

	"github.com/sntns/nemo/next/pkg/cnab"
)

func TestParameterSource(t *testing.T) {
	outputJSON := json.RawMessage(`{"name":"state"}`)
	dependencyOutputJSON := json.RawMessage(`{"dependency":"mysql","name":"url"}`)
	tests := []struct {
		name                          string
		source                        cnab.ParameterSource
		expectedOutput                string
		expectedDependency            string
		expectedOutputOfDependency    string
		expectedHasOutput             bool
		expectedHasOutputOfDependency bool
	}{
		{
			name: "output",
			source: cnab.ParameterSource{
				Priority: []string{"output"},
				Sources:  map[string]json.RawMessage{"output": outputJSON},
			},
			expectedOutput:    "state",
			expectedHasOutput: true,
		},
		{
			name: "output of a dependency",
			source: cnab.ParameterSource{
				Priority: []string{"dependencies.output"},
				Sources:  map[string]json.RawMessage{"dependencies.output": dependencyOutputJSON},
			},
			expectedDependency:            "mysql",
			expectedOutputOfDependency:    "url",
			expectedHasOutputOfDependency: true,
		},
		{
			name: "both",
			source: cnab.ParameterSource{
				Priority: []string{"dependencies.output", "output"},
				Sources: map[string]json.RawMessage{
					"output":              outputJSON,
					"dependencies.output": dependencyOutputJSON,
				},
			},
			expectedOutput:                "state",
			expectedHasOutput:             true,
			expectedDependency:            "mysql",
			expectedOutputOfDependency:    "url",
			expectedHasOutputOfDependency: true,
		},
		{
			name: "source that has no priority",
			source: cnab.ParameterSource{
				Sources: map[string]json.RawMessage{
					"output":              outputJSON,
					"dependencies.output": dependencyOutputJSON,
				},
			},
		},
		{
			name: "priority that has no source",
			source: cnab.ParameterSource{
				Priority: []string{"output", "dependencies.output"},
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			outputName, hasOutput := tc.source.FindOutput()
			if hasOutput != tc.expectedHasOutput {
				t.Errorf("Output: expected %v, got %v", tc.expectedHasOutput, hasOutput)
			}
			if outputName != tc.expectedOutput {
				t.Errorf("Output: expected %q, got %q", tc.expectedOutput, outputName)
			}

			dependencyName, outputName, hasOutputOfDependency := tc.source.FindDependencyOutput()
			if hasOutputOfDependency != tc.expectedHasOutputOfDependency {
				t.Errorf("DependencyOutput: expected %v, got %v", tc.expectedHasOutputOfDependency, hasOutputOfDependency)
			}
			if dependencyName != tc.expectedDependency {
				t.Errorf("DependencyOutput: expected the dependency %q, got %q", tc.expectedDependency, dependencyName)
			}
			if outputName != tc.expectedOutputOfDependency {
				t.Errorf("DependencyOutput: expected the output %q, got %q", tc.expectedOutputOfDependency, outputName)
			}
		})
	}
}

func TestHasParameterSource(t *testing.T) {
	cnabBundle := newParameterBundle(&definition.Schema{Type: "string"})
	if mustNewBundle(t, cnabBundle).HasParameterSource("domain") {
		t.Error("bundle without sources: expected domain to have no source")
	}

	cnabBundle.Custom["io.cnab.parameter-sources"] = newOutputSource("domain")
	extendedBundle := mustNewBundle(t, cnabBundle)
	if !extendedBundle.HasParameterSource("domain") {
		t.Error("expected domain to have a source")
	}
	if extendedBundle.HasParameterSource("port") {
		t.Error("expected port to have no source")
	}
}
