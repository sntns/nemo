package command

import (
	"errors"
	"strings"
	"testing"

	"github.com/sntns/nemo/next/pkg/errdefs"
)

func TestParseOneOffErrors(t *testing.T) {
	const secret = "s3cr3t"
	tests := []struct {
		name     string
		opts     InputOptions
		expected string
	}{
		{
			name:     "parameter without a value",
			opts:     InputOptions{parameters: []string{"log-level"}},
			expected: "invalid --param log-level: expected NAME=VALUE",
		},
		{
			name:     "parameter without a name",
			opts:     InputOptions{parameters: []string{"=info"}},
			expected: "NAME=VALUE",
		},
		{
			name:     "credential without a name",
			opts:     InputOptions{credentials: []string{"=value:" + secret}},
			expected: "invalid --credential: expected NAME=",
		},
		{
			name:     "credential without a source",
			opts:     InputOptions{credentials: []string{"value:" + secret}},
			expected: "invalid --credential: expected NAME=",
		},
		{
			name:     "credential without the kind of its source",
			opts:     InputOptions{credentials: []string{"token=" + secret}},
			expected: "invalid --credential token: expected token=env:VARIABLE",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := tc.opts.ParseCallerInputs()
			if !errors.Is(err, errdefs.ErrInvalid) {
				t.Fatalf("expected an invalid input, got %v", err)
			}
			if !strings.Contains(err.Error(), tc.expected) {
				t.Errorf("expected %q, got %q", tc.expected, err)
			}
			if strings.Contains(err.Error(), secret) {
				t.Errorf("expected no credential in the error, got %q", err)
			}
		})
	}
}
