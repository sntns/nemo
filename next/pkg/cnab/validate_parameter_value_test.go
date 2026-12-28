package cnab_test

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/cnabio/cnab-go/bundle/definition"
)

func TestValidateParameterValue(t *testing.T) {
	tests := []struct {
		name          string
		schema        *definition.Schema
		parameterName string
		value         any
		expectedError string
	}{
		{
			name:          "text",
			schema:        &definition.Schema{Type: "string"},
			parameterName: "domain",
			value:         "example.com",
		},
		{
			name:          "text that is not of the format",
			schema:        &definition.Schema{Type: "string", Format: "email"},
			parameterName: "domain",
			value:         "example.com",
			expectedError: "'example.com' is not valid email",
		},
		{
			// A later draft does not check the formats, unless it is told to.
			name: "text that is not of the format, in a later draft",
			schema: &definition.Schema{
				Schema: "https://json-schema.org/draft/2020-12/schema",
				Type:   "string",
				Format: "email",
			},
			parameterName: "domain",
			value:         "example.com",
			expectedError: "'example.com' is not valid email",
		},
		{
			name:          "file in base64",
			schema:        &definition.Schema{Type: "string", ContentEncoding: "base64"},
			parameterName: "domain",
			value:         "aGVsbG8=",
		},
		{
			name:          "file that is not in base64",
			schema:        &definition.Schema{Type: "string", ContentEncoding: "base64"},
			parameterName: "domain",
			value:         "!!!",
			expectedError: "value is not 'base64' encoded",
		},
		{
			name:          "parameter that the bundle does not have",
			schema:        &definition.Schema{Type: "string"},
			parameterName: "port",
			value:         "80",
			expectedError: "parameter port is not declared by bundle web",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			extendedBundle := mustNewBundle(t, newParameterBundle(tc.schema))

			err := extendedBundle.ValidateParameterValue(tc.parameterName, tc.value)
			if tc.expectedError != "" {
				checkErrorContains(t, err, tc.expectedError)
				return
			}
			if err != nil {
				t.Error(err)
			}
		})
	}
}

// A bundle comes from a registry: it must not make nemo read a file of this
// machine.
func TestValidateParameterValueWithSchemaFile(t *testing.T) {
	schemaPath := filepath.Join(t.TempDir(), "schema.json")
	if err := os.WriteFile(schemaPath, []byte(`{"type": "string", "enum": ["example.com"]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	schemaURL := "file://" + schemaPath
	if runtime.GOOS == "windows" {
		schemaURL = "file:///" + filepath.ToSlash(schemaPath)
	}
	extendedBundle := mustNewBundle(t, newParameterBundle(&definition.Schema{Ref: schemaURL}))

	err := extendedBundle.ValidateParameterValue("domain", "example.com")
	checkErrorContains(t, err, "a definition cannot refer to another schema: file://")
}

func TestValidateParameterValueHidesSecrets(t *testing.T) {
	isTrue := true
	sensitiveBundle := newParameterBundle(&definition.Schema{
		Type:      "string",
		Format:    "email",
		WriteOnly: &isTrue,
	})
	sourcedBundle := newParameterBundle(&definition.Schema{
		Type:   "string",
		Format: "email",
	})
	sourcedBundle.Custom["io.cnab.parameter-sources"] = newOutputSource("domain")

	t.Run("sensitive parameter", func(t *testing.T) {
		err := mustNewBundle(t, sensitiveBundle).ValidateParameterValue("domain", "Hunter2")
		checkErrorContains(t, err, "parameter domain: value does not match the definition of the parameter")
		if strings.Contains(err.Error(), "Hunter2") {
			t.Errorf("expected the error to hide the value, got %q", err)
		}
	})

	t.Run("parameter read from an output", func(t *testing.T) {
		err := mustNewBundle(t, sourcedBundle).ValidateParameterValue("domain", "Hunter2")
		checkErrorContains(t, err, "parameter domain: value does not match the definition of the parameter")
		if strings.Contains(err.Error(), "Hunter2") {
			t.Errorf("expected the error to hide the value, got %q", err)
		}
	})
}
