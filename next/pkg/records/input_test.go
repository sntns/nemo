package records_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/sntns/nemo/next/pkg/records"
)

func TestInputValueEqual(t *testing.T) {
	secret := records.NewSensitiveInput([]byte("hunter2"), "", records.InputValue{})
	versionedSecret := records.NewSensitiveInput([]byte("hunter2"), "1", records.InputValue{})
	plainInput := records.NewPlainInput("hunter2")

	tests := []struct {
		name     string
		a        records.InputValue
		b        records.InputValue
		expected bool
	}{
		{
			name:     "same plain value",
			a:        records.NewPlainInput("info"),
			b:        records.NewPlainInput("info"),
			expected: true,
		},
		{
			name:     "other plain value",
			a:        records.NewPlainInput("info"),
			b:        records.NewPlainInput("debug"),
			expected: false,
		},
		{
			name:     "same secret",
			a:        secret,
			b:        records.NewSensitiveInput([]byte("hunter2"), "", secret),
			expected: true,
		},
		{
			name:     "other secret",
			a:        secret,
			b:        records.NewSensitiveInput([]byte("hunter3"), "", secret),
			expected: false,
		},
		{
			name:     "same secret with another salt",
			a:        secret,
			b:        records.NewSensitiveInput([]byte("hunter2"), "", records.InputValue{}),
			expected: false,
		},
		{
			name:     "other secret with the same version",
			a:        versionedSecret,
			b:        records.NewSensitiveInput([]byte("hunter3"), "1", versionedSecret),
			expected: true,
		},
		{
			name:     "same secret with another version",
			a:        versionedSecret,
			b:        records.NewSensitiveInput([]byte("hunter2"), "2", versionedSecret),
			expected: false,
		},
		{
			name:     "secret that gets a version",
			a:        secret,
			b:        records.NewSensitiveInput([]byte("hunter2"), "1", secret),
			expected: false,
		},
		{
			name:     "secret that becomes plain",
			a:        secret,
			b:        plainInput,
			expected: false,
		},
		{
			name:     "plain value that becomes secret",
			a:        plainInput,
			b:        records.NewSensitiveInput([]byte("hunter2"), "", plainInput),
			expected: false,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.a.Equal(tc.b); got != tc.expected {
				t.Errorf("a.Equal(b): expected %v, got %v", tc.expected, got)
			}
			if got := tc.b.Equal(tc.a); got != tc.expected {
				t.Errorf("b.Equal(a): expected %v, got %v", tc.expected, got)
			}
		})
	}
}

func TestSensitiveInputHidesValue(t *testing.T) {
	secret := records.NewSensitiveInput([]byte("hunter2"), "", records.InputValue{})
	secretJSON, err := json.Marshal(secret)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(secretJSON), "hunter2") {
		t.Errorf("expected no secret value, got %s", secretJSON)
	}
}

// If the digest changed, every installation that has a secret would be upgraded.
func TestSensitiveInputDigest(t *testing.T) {
	secret := records.NewSensitiveInput([]byte("hunter2"), "", records.InputValue{Salt: "NaCl"})

	expected := records.InputValue{
		Salt:   "NaCl",
		Digest: "sha256:5cca3fffb01b0faeb9f287e0ac91027494c458e565c5716df9923aea47947189",
	}
	if secret != expected {
		t.Errorf("expected %+v, got %+v", expected, secret)
	}
}
