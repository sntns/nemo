package cnab_test

import (
	"testing"

	"github.com/sntns/nemo/next/pkg/cnab"
)

func TestFormatParameterValue(t *testing.T) {
	tests := []struct {
		name         string
		value        any
		expectedText string
	}{
		{
			name:         "no value",
			value:        nil,
			expectedText: "",
		},
		{
			name:         "text",
			value:        `a "quoted" text`,
			expectedText: `a "quoted" text`,
		},
		{
			name:         "number",
			value:        8080,
			expectedText: "8080",
		},
		{
			name:         "boolean",
			value:        true,
			expectedText: "true",
		},
		{
			name:         "object",
			value:        map[string]any{"foo": 23},
			expectedText: `{"foo":23}`,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			text, err := cnab.FormatParameterValue("domain", tc.value)
			if err != nil {
				t.Fatal(err)
			}
			if text != tc.expectedText {
				t.Errorf("expected %q, got %q", tc.expectedText, text)
			}
		})
	}

	t.Run("value that JSON does not have", func(t *testing.T) {
		_, err := cnab.FormatParameterValue("domain", func() {})
		checkErrorContains(t, err, "parameter domain: the value cannot be written as JSON: ")
	})
}
