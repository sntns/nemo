package records_test

import (
	"encoding/json"
	"testing"

	"github.com/sntns/nemo/next/pkg/records"
)

func TestValueJSON(t *testing.T) {
	tests := []struct {
		name         string
		value        records.Value
		expectedJSON string
	}{
		{name: "empty", value: "", expectedJSON: `""`},
		{name: "URL", value: "https://api?a=1&b=2", expectedJSON: `"https://api?a=1\u0026b=2"`},
		{name: "control characters", value: "line\nline\x00é", expectedJSON: `"line\nline\u0000é"`},
		{name: "not UTF-8", value: "\xff\xfe", expectedJSON: `{"base64":"//4="}`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			outputJSON, err := json.Marshal(records.Output{Value: &tc.value})
			if err != nil {
				t.Fatal(err)
			}
			if expectedOutputJSON := `{"value":` + tc.expectedJSON + `}`; string(outputJSON) != expectedOutputJSON {
				t.Errorf("expected %s, got %s", expectedOutputJSON, outputJSON)
			}
			var decodedOutput records.Output
			if err := json.Unmarshal(outputJSON, &decodedOutput); err != nil {
				t.Fatal(err)
			}
			if *decodedOutput.Value != tc.value {
				t.Errorf("expected %q once decoded, got %q", tc.value, *decodedOutput.Value)
			}
		})
	}
}
