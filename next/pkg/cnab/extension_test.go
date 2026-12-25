package cnab_test

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/cnabio/cnab-go/bundle"

	"github.com/sntns/nemo/next/pkg/cnab"
)

func TestExtensionWrite(t *testing.T) {
	dependencies := cnab.Dependencies{
		Requires: map[string]cnab.Dependency{
			"mysql": {Bundle: "somecloud/mysql"},
		},
	}
	compose := cnab.Compose{
		SchemaVersion: cnab.ComposeSchemaVersion,
		Documents: []cnab.ComposeDocument{
			{
				Name:   "compose.yaml",
				Config: map[string]any{"services": map[string]any{"web": map[string]any{"image": "nginx"}}},
			},
		},
	}
	parameterSources := cnab.ParameterSources{
		"state": {
			Priority: []string{cnab.SourceOutput},
			Sources:  map[string]json.RawMessage{cnab.SourceOutput: json.RawMessage(`{"name":"state"}`)},
		},
	}
	outputValues := cnab.OutputValues{
		"url": {Value: "https://${DOMAIN}"},
	}

	t.Run("read again", func(t *testing.T) {
		cnabBundle := newMinimalBundle()
		cnabBundle.RequiredExtensions = nil
		// The first Write has to make the map.
		cnabBundle.Custom = nil
		writeErrors := map[string]error{
			"docker":            cnab.DockerExtension.Write(&cnabBundle, cnab.Docker{Privileged: true}),
			"dependencies":      cnab.DependenciesExtension.Write(&cnabBundle, dependencies),
			"compose":           cnab.ComposeExtension.Write(&cnabBundle, compose),
			"parameter sources": cnab.ParameterSourcesExtension.Write(&cnabBundle, parameterSources),
			"outputs":           cnab.OutputsExtension.Write(&cnabBundle, outputValues),
		}
		for extensionName, err := range writeErrors {
			if err != nil {
				t.Fatalf("%s: %v", extensionName, err)
			}
		}

		extendedBundle := mustNewBundle(t, cnabBundle)
		expectedBundle := cnab.ExtendedBundle{
			Bundle:           cnabBundle,
			Docker:           &cnab.Docker{Privileged: true},
			Dependencies:     &dependencies,
			Compose:          &compose,
			ParameterSources: &parameterSources,
			OutputValues:     &outputValues,
		}
		if !reflect.DeepEqual(extendedBundle, expectedBundle) {
			t.Errorf("expected %+v, got %+v", expectedBundle, extendedBundle)
		}
	})

	t.Run("against its schema", func(t *testing.T) {
		var cnabBundle bundle.Bundle
		err := cnab.ComposeExtension.Write(&cnabBundle, cnab.Compose{SchemaVersion: cnab.ComposeSchemaVersion})
		checkErrorContains(t, err, "io.nemo.compose: ")

		_, isWritten := cnabBundle.Custom["io.nemo.compose"]
		if isWritten {
			t.Error("expected the bundle to stay as it was, it has the extension")
		}
	})
}

func TestExtensionRequiredBy(t *testing.T) {
	tests := []struct {
		name                 string
		requiredExtensions   []string
		expectedDocker       bool
		expectedDependencies bool
		expectedCompose      bool
	}{
		{
			name: "nothing required",
		},
		{
			name:                 "key",
			requiredExtensions:   []string{"io.cnab.dependencies", "io.cnab.docker"},
			expectedDocker:       true,
			expectedDependencies: true,
		},
		{
			name:               "shorthand",
			requiredExtensions: []string{"docker"},
			expectedDocker:     true,
		},
		{
			name:               "part of the key",
			requiredExtensions: []string{"io.cnab"},
		},
		{
			// The compose extension has no shorthand.
			name:               "empty name",
			requiredExtensions: []string{""},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cnabBundle := bundle.Bundle{RequiredExtensions: tc.requiredExtensions}

			isDockerRequired := cnab.DockerExtension.RequiredBy(cnabBundle)
			if isDockerRequired != tc.expectedDocker {
				t.Errorf("Docker: expected %v, got %v", tc.expectedDocker, isDockerRequired)
			}
			areDependenciesRequired := cnab.DependenciesExtension.RequiredBy(cnabBundle)
			if areDependenciesRequired != tc.expectedDependencies {
				t.Errorf("dependencies: expected %v, got %v", tc.expectedDependencies, areDependenciesRequired)
			}
			isComposeRequired := cnab.ComposeExtension.RequiredBy(cnabBundle)
			if isComposeRequired != tc.expectedCompose {
				t.Errorf("compose: expected %v, got %v", tc.expectedCompose, isComposeRequired)
			}
		})
	}
}
