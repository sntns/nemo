package engine

import (
	"encoding/json"
	"testing"

	"github.com/sntns/nemo/next/pkg/records"
)

// What nemo does not know to be public is hidden.
func TestInstallationInfoHidesValues(t *testing.T) {
	const bundleJSON = `{
		"schemaVersion": "1.2.0", "name": "vault", "version": "2.3.0",
		"invocationImages": [{"imageType": "docker", "image": "registry.example.com/vault-installer:2.3.0"}],
		"definitions": {
			"text": {"type": "string"},
			"secret": {"type": "string", "writeOnly": true}
		},
		"outputs": {
			"url": {"definition": "text", "path": "/cnab/app/outputs/url"},
			"receipt": {"definition": "text", "path": "/cnab/app/outputs/receipt"},
			"key": {"definition": "secret", "path": "/cnab/app/outputs/key"}
		}
	}`
	value := func(text string) *records.Value {
		recordedValue := records.Value(text)
		return &recordedValue
	}
	installation := &records.Installation{
		Bundle: records.BundleRef{Digest: "sha256:1"},
		Inputs: records.Inputs{Parameters: map[string]records.InputValue{
			"size":     records.NewPlainInput("small"),
			"password": records.NewSensitiveInput([]byte("s3cr3t"), "", records.InputValue{}),
		}},
		Outputs: map[string]records.Output{
			"url":     {Value: value("http://vault"), RunID: "01", LostRunID: "02"},
			"receipt": {LostRunID: "02"},
			"key":     {Value: value("k3y"), RunID: "01"},
			"former":  {Value: value("of a former version"), RunID: "01"},
		},
	}

	tests := []struct {
		name            string
		bundles         map[string][]byte
		expectedOutputs map[string]string
	}{
		{
			name:    "bundle of the records",
			bundles: map[string][]byte{"sha256:1": []byte(bundleJSON)},
			expectedOutputs: map[string]string{
				"url":     "http://vault",
				"receipt": "(lost)",
				"key":     "(sensitive)",
				"former":  "(sensitive)",
			},
		},
		{
			name: "bundle that is missing",
			expectedOutputs: map[string]string{
				"url":     "(sensitive)",
				"receipt": "(lost)",
				"key":     "(sensitive)",
				"former":  "(sensitive)",
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			stackRecords := &records.StackRecords{}
			for digest, bundle := range tc.bundles {
				stackRecords.Bundles = map[string]json.RawMessage{digest: bundle}
			}
			installationInfo := newInstallationInfo(stackRecords, "vault", installation)
			for _, output := range installationInfo.Outputs {
				if output.DisplayedValue != tc.expectedOutputs[output.Name] {
					t.Errorf("expected %q for output %s, got %q", tc.expectedOutputs[output.Name], output.Name, output.DisplayedValue)
				}
				if output.Outdated != (output.Name == "url") {
					t.Errorf("expected only url to be outdated, got %t for %s", output.Outdated, output.Name)
				}
			}
			password, size := installationInfo.Parameters[0], installationInfo.Parameters[1]
			if password.DisplayedValue != "(sensitive)" || !password.Sensitive || password.Value != nil {
				t.Errorf("expected a hidden password, got %+v", password)
			}
			if size.DisplayedValue != "small" || size.Sensitive {
				t.Errorf("expected the size, got %+v", size)
			}
		})
	}
}
