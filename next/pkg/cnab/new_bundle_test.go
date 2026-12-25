package cnab_test

import (
	"os"
	"reflect"
	"testing"

	"github.com/cnabio/cnab-go/bundle"
	"github.com/cnabio/cnab-go/bundle/definition"
	"github.com/cnabio/cnab-go/schema"

	"github.com/sntns/nemo/next/pkg/cnab"
)

func TestUnmarshalBundle(t *testing.T) {
	t.Run("bundle built by nemo", func(t *testing.T) {
		bundleJSON, err := os.ReadFile("testdata/unmarshal_bundle.json")
		if err != nil {
			t.Fatal(err)
		}
		extendedBundle, err := cnab.UnmarshalBundle(bundleJSON)
		if err != nil {
			t.Fatal(err)
		}

		if !reflect.DeepEqual(extendedBundle.Docker, &cnab.Docker{}) {
			t.Errorf("expected Docker without privileges, got %+v", extendedBundle.Docker)
		}
		expectedDependencies := &cnab.Dependencies{
			Sequence: []string{"storage", "mysql"},
			Requires: map[string]cnab.Dependency{
				"storage": {Bundle: "somecloud/blob-storage"},
				"mysql": {
					Bundle: "somecloud/mysql",
					Version: &cnab.DependencyVersion{
						Ranges:           []string{"5.7.x"},
						AllowPrereleases: true,
					},
				},
			},
		}
		if !reflect.DeepEqual(extendedBundle.Dependencies, expectedDependencies) {
			t.Errorf("expected the dependencies %+v, got %+v", expectedDependencies, extendedBundle.Dependencies)
		}
		if extendedBundle.Compose == nil {
			t.Fatal("expected a compose document, got none")
		}
		if extendedBundle.Compose.Documents[0].Name != "compose.yaml" {
			t.Errorf("expected the document compose.yaml, got %s", extendedBundle.Compose.Documents[0].Name)
		}
	})

	t.Run("bundle built by Porter", func(t *testing.T) {
		bundleJSON, err := os.ReadFile("testdata/unmarshal_porter_bundle.json")
		if err != nil {
			t.Fatal(err)
		}
		extendedBundle, err := cnab.UnmarshalBundle(bundleJSON)
		if err != nil {
			t.Fatal(err)
		}

		if !reflect.DeepEqual(extendedBundle.Docker, &cnab.Docker{Privileged: true}) {
			t.Errorf("expected Docker with privileges, got %+v", extendedBundle.Docker)
		}
		if !extendedBundle.HasParameterSource("porter-state") {
			t.Error("expected porter-state to have a source")
		}
		if !extendedBundle.HasParameterSource("database-url") {
			t.Error("expected database-url to have a source")
		}
		if extendedBundle.Compose != nil {
			t.Errorf("expected no compose document, got %+v", extendedBundle.Compose)
		}
	})

	t.Run("not a bundle.json", func(t *testing.T) {
		_, err := cnab.UnmarshalBundle([]byte("[]"))
		checkErrorContains(t, err, "cannot decode bundle: ")
	})
}

func TestNewBundle(t *testing.T) {
	t.Run("without extensions", func(t *testing.T) {
		cnabBundle := newMinimalBundle()
		cnabBundle.RequiredExtensions = nil
		cnabBundle.Custom = nil
		extendedBundle := mustNewBundle(t, cnabBundle)

		expectedBundle := cnab.ExtendedBundle{Bundle: cnabBundle}
		if !reflect.DeepEqual(extendedBundle, expectedBundle) {
			t.Errorf("expected every extension to be nil, got %+v", extendedBundle)
		}
	})

	t.Run("Docker with privileges", func(t *testing.T) {
		cnabBundle := newMinimalBundle()
		cnabBundle.Custom["io.cnab.docker"] = map[string]any{"privileged": true}
		extendedBundle := mustNewBundle(t, cnabBundle)

		if !reflect.DeepEqual(extendedBundle.Docker, &cnab.Docker{Privileged: true}) {
			t.Errorf("expected Docker with privileges, got %+v", extendedBundle.Docker)
		}
	})

	// Porter writes null for an extension that its manifest requires without a
	// configuration.
	t.Run("Docker without configuration", func(t *testing.T) {
		cnabBundle := newMinimalBundle()
		cnabBundle.Custom["io.cnab.docker"] = nil
		extendedBundle := mustNewBundle(t, cnabBundle)

		if !reflect.DeepEqual(extendedBundle.Docker, &cnab.Docker{}) {
			t.Errorf("expected Docker without privileges, got %+v", extendedBundle.Docker)
		}
	})

	for _, schemaVersion := range []schema.Version{"1.0.0", "1.1.0", "1.2.0", "v1.2.0"} {
		t.Run("schema version "+string(schemaVersion), func(t *testing.T) {
			cnabBundle := newMinimalBundle()
			cnabBundle.SchemaVersion = schemaVersion
			mustNewBundle(t, cnabBundle)
		})
	}
}

// Each case is a change that makes a valid bundle invalid.
func TestNewBundleRefusal(t *testing.T) {
	// cnab-go would accept the default value: it takes the port of the proxy for a
	// property of the settings (GO-2026-6941).
	nestedPropertySchema := &definition.Schema{
		Type: "object",
		Properties: map[string]*definition.Schema{
			"proxy": {
				Properties: map[string]*definition.Schema{"port": {}},
			},
		},
		AdditionalProperties: false,
		Default: map[string]any{
			"proxy": map[string]any{"port": 1},
			"port":  1,
		},
	}
	stringSchema := &definition.Schema{Type: "string"}
	location := &bundle.Location{EnvironmentVariable: "SETTINGS"}

	tests := []struct {
		name          string
		change        func(cnabBundle *bundle.Bundle)
		expectedError string
	}{
		{
			name: "no schema version",
			change: func(cnabBundle *bundle.Bundle) {
				cnabBundle.SchemaVersion = ""
			},
			expectedError: "invalid bundle: bundle validation failed: invalid schema version",
		},
		{
			name: "unsupported schema version",
			change: func(cnabBundle *bundle.Bundle) {
				cnabBundle.SchemaVersion = "2.0.0"
			},
			expectedError: "unsupported bundle schema version 2.0.0: supported versions are 1.0.0 || 1.1.0 || 1.2.0",
		},
		{
			name: "no invocation image",
			change: func(cnabBundle *bundle.Bundle) {
				cnabBundle.InvocationImages = nil
			},
			expectedError: "invalid bundle: at least one invocation image must be defined in the bundle",
		},
		{
			name: "invocation image without a tag",
			change: func(cnabBundle *bundle.Bundle) {
				cnabBundle.InvocationImages[0].Image = "gill"
			},
			expectedError: "invalid bundle: tag is required",
		},
		{
			name: "version latest",
			change: func(cnabBundle *bundle.Bundle) {
				cnabBundle.Version = "latest"
			},
			expectedError: "invalid bundle: 'latest' is not a valid bundle version",
		},
		{
			name: "required extension without its entry",
			change: func(cnabBundle *bundle.Bundle) {
				cnabBundle.Custom = nil
			},
			expectedError: "invalid bundle: required extension 'io.cnab.docker' is not defined in the Custom section of the bundle",
		},
		{
			name: "extension required twice",
			change: func(cnabBundle *bundle.Bundle) {
				cnabBundle.RequiredExtensions = []string{"io.cnab.docker", "io.cnab.docker"}
			},
			expectedError: "invalid bundle: required extension 'io.cnab.docker' is already declared",
		},
		{
			name: "parameter without a definition",
			change: func(cnabBundle *bundle.Bundle) {
				cnabBundle.Parameters = map[string]bundle.Parameter{"settings": {Definition: "settings", Destination: location}}
			},
			expectedError: `invalid bundle: validation failed for parameter "settings": unable to find definition settings`,
		},
		{
			name: "parameter that names no definition",
			change: func(cnabBundle *bundle.Bundle) {
				cnabBundle.Parameters = map[string]bundle.Parameter{"settings": {Destination: location}}
			},
			expectedError: `invalid bundle: validation failed for parameter "settings": definition must be provided`,
		},
		{
			name: "parameter without a destination",
			change: func(cnabBundle *bundle.Bundle) {
				cnabBundle.Definitions = definition.Definitions{"settings": stringSchema}
				cnabBundle.Parameters = map[string]bundle.Parameter{"settings": {Definition: "settings"}}
			},
			expectedError: `invalid bundle: validation failed for parameter "settings": parameter destination must be provided`,
		},
		{
			name: "parameter written among the outputs",
			change: func(cnabBundle *bundle.Bundle) {
				cnabBundle.Definitions = definition.Definitions{"settings": stringSchema}
				cnabBundle.Parameters = map[string]bundle.Parameter{
					"settings": {
						Definition:  "settings",
						Destination: &bundle.Location{Path: "/cnab/app/outputs/settings"},
					},
				}
			},
			expectedError: `invalid bundle: validation failed for parameter "settings": Path`,
		},
		{
			name: "default value of a parameter against its definition",
			change: func(cnabBundle *bundle.Bundle) {
				cnabBundle.Definitions = definition.Definitions{"settings": nestedPropertySchema}
				cnabBundle.Parameters = map[string]bundle.Parameter{"settings": {Definition: "settings", Destination: location}}
			},
			expectedError: `invalid bundle: validation failed for parameter "settings": default value map[port:1 proxy:map[port:1]]: `,
		},
		{
			name: "credential without a destination",
			change: func(cnabBundle *bundle.Bundle) {
				cnabBundle.Credentials = map[string]bundle.Credential{"token": {}}
			},
			expectedError: `invalid bundle: validation failed for credential "token": credential env or path must be supplied`,
		},
		{
			name: "output outside the outputs",
			change: func(cnabBundle *bundle.Bundle) {
				cnabBundle.Definitions = definition.Definitions{"settings": stringSchema}
				cnabBundle.Outputs = map[string]bundle.Output{"settings": {Definition: "settings", Path: "/etc/settings"}}
			},
			expectedError: `invalid bundle: validation failed for output "settings": path "/etc/settings" must be a clean path`,
		},
		{
			name: "default value of an output against its definition",
			change: func(cnabBundle *bundle.Bundle) {
				cnabBundle.Definitions = definition.Definitions{"settings": nestedPropertySchema}
				cnabBundle.Outputs = map[string]bundle.Output{"settings": {Definition: "settings", Path: "/cnab/app/outputs/settings"}}
			},
			expectedError: `invalid bundle: validation failed for output "settings": default value map[port:1 proxy:map[port:1]]: `,
		},
		{
			name: "docker against its schema",
			change: func(cnabBundle *bundle.Bundle) {
				cnabBundle.Custom["io.cnab.docker"] = map[string]any{"privileged": "yes"}
			},
			expectedError: "invalid bundle: io.cnab.docker: ",
		},
		{
			name: "dependencies against their schema",
			change: func(cnabBundle *bundle.Bundle) {
				cnabBundle.Custom["io.cnab.dependencies"] = map[string]any{"requires": map[string]any{}}
			},
			expectedError: "invalid bundle: io.cnab.dependencies: ",
		},
		{
			name: "parameter source of an unknown type",
			change: func(cnabBundle *bundle.Bundle) {
				cnabBundle.Custom["io.cnab.parameter-sources"] = map[string]any{
					"state": map[string]any{
						"priority": []any{"dependency"},
						"sources":  map[string]any{"output": map[string]any{"name": "state"}},
					},
				}
			},
			expectedError: "invalid bundle: io.cnab.parameter-sources: ",
		},
		{
			name: "outputs against their schema",
			change: func(cnabBundle *bundle.Bundle) {
				cnabBundle.Custom["io.nemo.outputs"] = map[string]any{"url": "https://example.com"}
			},
			expectedError: "invalid bundle: io.nemo.outputs: ",
		},
		{
			name: "compose without a document",
			change: func(cnabBundle *bundle.Bundle) {
				cnabBundle.Custom["io.nemo.compose"] = map[string]any{
					"schemaVersion": "1.0.0",
					"compose":       []any{},
				}
			},
			expectedError: "invalid bundle: io.nemo.compose: ",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cnabBundle := newMinimalBundle()
			tc.change(&cnabBundle)

			_, err := cnab.NewBundle(cnabBundle)
			checkErrorContains(t, err, tc.expectedError)
		})
	}
}
