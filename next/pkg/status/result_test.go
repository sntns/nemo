package status_test

import (
	"testing"

	"github.com/sntns/nemo/next/pkg/status"
)

func TestResultString(t *testing.T) {
	components := map[string]status.Report{
		"web":  {Status: status.Failed, Message: "missing"},
		"api":  {Status: status.Ready},
		"jobs": {Status: status.Pending},
	}
	tests := []struct {
		name     string
		status   status.Result
		expected string
	}{
		{
			name: "ready",
			status: status.NewResult(status.Report{
				Status:     status.Ready,
				Components: map[string]status.Report{"api": {Status: status.Ready}},
			}),
			expected: "Ready",
		},
		{
			name: "messages of the components",
			status: status.NewResult(status.Report{
				Status:     status.Failed,
				Components: components,
			}),
			expected: "Failed: jobs Pending; web missing",
		},
		{
			name: "message of the bundle",
			status: status.NewResult(status.Report{
				Status:     status.Failed,
				Message:    "the disk is full",
				Components: components,
			}),
			expected: "Failed: the disk is full",
		},
		{
			name:     "unknown",
			status:   status.NewUnknownResult("it has no credential"),
			expected: "unknown: it has no credential",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.status.String(); got != tc.expected {
				t.Errorf("expected %q, got %q", tc.expected, got)
			}
		})
	}
}
