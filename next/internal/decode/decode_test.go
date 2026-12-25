package decode_test

import (
	"testing"

	"github.com/sntns/nemo/next/internal/decode"
)

func TestStrict(t *testing.T) {
	tests := []struct {
		name          string
		document      map[string]any
		expectedError string
	}{
		{
			name:     "a known field",
			document: map[string]any{"type": "nfs"},
		},
		{
			name:          "an unknown field",
			document:      map[string]any{"type": "nfs", "tpye": "nfs"},
			expectedError: `json: unknown field "tpye"`,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var settings struct {
				Type string `json:"type"`
			}
			err := decode.Strict(tc.document, &settings)
			if tc.expectedError != "" {
				if err == nil || err.Error() != tc.expectedError {
					t.Errorf("expected the error %q, got %v", tc.expectedError, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if settings.Type != "nfs" {
				t.Errorf("expected the type nfs, got %q", settings.Type)
			}
		})
	}
}
