package cnab_test

import (
	"testing"

	"github.com/cnabio/cnab-go/bundle/definition"
)

func TestIsSensitiveParameter(t *testing.T) {
	isTrue := true
	isFalse := false
	tests := []struct {
		name              string
		writeOnly         *bool
		parameterName     string
		expectedSensitive bool
	}{
		{
			name:              "writeOnly",
			writeOnly:         &isTrue,
			parameterName:     "domain",
			expectedSensitive: true,
		},
		{
			name:              "not writeOnly",
			writeOnly:         &isFalse,
			parameterName:     "domain",
			expectedSensitive: false,
		},
		{
			name:              "nothing said",
			parameterName:     "domain",
			expectedSensitive: false,
		},
		{
			name:              "parameter that the bundle does not have",
			writeOnly:         &isTrue,
			parameterName:     "port",
			expectedSensitive: false,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			extendedBundle := mustNewBundle(t, newParameterBundle(&definition.Schema{
				Type:      "string",
				WriteOnly: tc.writeOnly,
			}))

			sensitive := extendedBundle.IsSensitiveParameter(tc.parameterName)
			if sensitive != tc.expectedSensitive {
				t.Errorf("expected %v, got %v", tc.expectedSensitive, sensitive)
			}
		})
	}
}
