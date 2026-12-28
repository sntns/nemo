package cnab_test

import "testing"

func TestCheckRequiredExtensions(t *testing.T) {
	tests := []struct {
		name              string
		requiredExtension string
		content           map[string]any
		expectedError     string
	}{
		{
			name:              "dependencies",
			requiredExtension: "io.cnab.dependencies",
			content: map[string]any{
				"requires": map[string]any{"mysql": map[string]any{"bundle": "somecloud/mysql"}},
			},
		},
		{
			name:              "parameter sources",
			requiredExtension: "io.cnab.parameter-sources",
			content:           newOutputSource("state"),
		},
		{
			name:              "Docker by its shorthand",
			requiredExtension: "docker",
			content:           map[string]any{},
		},
		{
			name:              "extension that nobody knows",
			requiredExtension: "donuts",
			content:           map[string]any{},
			expectedError:     "unsupported required extension: donuts",
		},
		{
			name:              "file parameters of Porter",
			requiredExtension: "sh.porter.file-parameters",
			content:           map[string]any{},
		},
		{
			name:              "directory parameters of Porter",
			requiredExtension: "sh.porter.directory-parameters",
			content:           map[string]any{},
			expectedError:     "unsupported required extension: sh.porter.directory-parameters",
		},
		{
			name:              "compose",
			requiredExtension: "io.nemo.compose",
			content: map[string]any{
				"schemaVersion": "1.0.0",
				"compose":       []any{map[string]any{"config": map[string]any{}}},
			},
			expectedError: "io.nemo.compose must not be listed in requiredExtensions: it is read by the installer, and other CNAB runtimes would refuse the bundle",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cnabBundle := newMinimalBundle()
			cnabBundle.RequiredExtensions = append(cnabBundle.RequiredExtensions, tc.requiredExtension)
			cnabBundle.Custom[tc.requiredExtension] = tc.content

			err := mustNewBundle(t, cnabBundle).CheckRequiredExtensions()
			errorText := ""
			if err != nil {
				errorText = err.Error()
			}
			if errorText != tc.expectedError {
				t.Errorf("expected the error %q, got %q", tc.expectedError, errorText)
			}
		})
	}
}
