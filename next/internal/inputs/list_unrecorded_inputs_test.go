package inputs_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/sntns/nemo/next/internal/inputs"
	"github.com/sntns/nemo/next/pkg/records"
)

func TestListUnrecordedInputs(t *testing.T) {
	bundleJSON := strings.NewReplacer(
		`"applyTo": ["install", "upgrade"], "required": true`, `"required": true`,
		`"audit": {"env": "AUDIT", "applyTo": ["io.cnab.status"], "required": true}`, `"audit": {"env": "AUDIT"}, "proxy": {"env": "PROXY"}`,
	).Replace(apiBundleJSON)
	bundle := decodeBundle(t, bundleJSON).Bundle
	recordedInputs := records.Inputs{
		Parameters: map[string]records.InputValue{
			"log-level": records.NewPlainInput("info"),
			"password":  {Digest: "aa"},
			"db-url":    {Digest: "bb"},
			"state":     {Digest: "cc"},
		},
		Credentials: map[string]records.InputValue{
			"audit": {Digest: "dd"},
		},
	}

	unrecordedInputs := inputs.ListUnrecordedInputs(bundle, recordedInputs, records.ActionUninstall)

	expectedCredentials := []string{"audit", "token"}
	if !slices.Equal(unrecordedInputs.Credentials, expectedCredentials) {
		t.Errorf("expected the credentials %v, got %v", expectedCredentials, unrecordedInputs.Credentials)
	}
	expectedParameters := []string{"password", "size"}
	if !slices.Equal(unrecordedInputs.Parameters, expectedParameters) {
		t.Errorf("expected the parameters %v, got %v", expectedParameters, unrecordedInputs.Parameters)
	}

	// The records have the value of a required parameter.
	recordedInputs.Parameters["size"] = records.NewPlainInput("3")
	unrecordedInputs = inputs.ListUnrecordedInputs(bundle, recordedInputs, records.ActionUninstall)
	if slices.Contains(unrecordedInputs.Parameters, "size") {
		t.Errorf("expected no size, which is recorded, got %v", unrecordedInputs.Parameters)
	}
}

// The bundle has the value of a secret that was left at its default.
func TestListUnrecordedInputsWithDefault(t *testing.T) {
	bundleJSON := strings.Replace(apiBundleJSON, `"secret": {"type": "string", "writeOnly": true}`, `"secret": {"type": "string", "writeOnly": true, "default": "changeme"}`, 1)
	tests := []struct {
		name             string
		recordedPassword records.InputValue
		expected         bool
	}{
		{
			name:             "the default",
			recordedPassword: records.NewSensitiveInput([]byte("changeme"), "", records.InputValue{}),
			expected:         false,
		},
		{
			name:             "another value",
			recordedPassword: records.NewSensitiveInput([]byte("hunter2"), "", records.InputValue{}),
			expected:         true,
		},
		{
			name:             "a version",
			recordedPassword: records.InputValue{Version: "1"},
			expected:         true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			recordedInputs := records.Inputs{
				Parameters: map[string]records.InputValue{
					"password": tc.recordedPassword,
				},
			}
			unrecordedInputs := inputs.ListUnrecordedInputs(decodeBundle(t, bundleJSON).Bundle, recordedInputs, records.ActionUninstall)
			if slices.Contains(unrecordedInputs.Parameters, "password") != tc.expected {
				t.Errorf("expected the password: %t, got %v", tc.expected, unrecordedInputs.Parameters)
			}
		})
	}
}
