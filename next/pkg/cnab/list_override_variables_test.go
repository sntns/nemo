package cnab_test

import (
	"slices"
	"testing"

	"github.com/sntns/nemo/next/pkg/cnab"
)

func TestListOverrideVariables(t *testing.T) {
	tests := []struct {
		name              string
		override          string
		expectedVariables []string
		expectedError     string
	}{
		{
			name: "secrets and configs",
			override: `
services:
  proxy:
    environment: { ACME_KEY: "${NOT_A_SOURCE}" }
    secrets: !reset []
secrets:
  acme-secret: { environment: ACME_SECRET }
  pinned: { content: inline }
configs:
  acme: { environment: ACME_CONFIG }
  again: { environment: ACME_SECRET }
`,
			expectedVariables: []string{"ACME_CONFIG", "ACME_SECRET"},
		},
		{
			name:     "empty",
			override: "  \n",
		},
		{
			name:          "list",
			override:      "- a list",
			expectedError: "override: not a compose document: expected a mapping with keys such as services, secrets or configs",
		},
		{
			name:          "not YAML",
			override:      "services: [",
			expectedError: "override: yaml: ",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			variables, err := cnab.ListOverrideVariables(tc.override)
			if tc.expectedError != "" {
				checkErrorContains(t, err, tc.expectedError)
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(variables, tc.expectedVariables) {
				t.Errorf("expected %v, got %v", tc.expectedVariables, variables)
			}
		})
	}
}
