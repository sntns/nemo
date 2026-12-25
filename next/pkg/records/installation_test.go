package records_test

import (
	"testing"

	"github.com/sntns/nemo/next/pkg/records"
)

func TestIsPresent(t *testing.T) {
	target := records.TargetID{Kind: "swarm", ID: "one"}
	tests := []struct {
		name         string
		installation *records.Installation
		expected     bool
	}{
		{
			name:         "not recorded",
			installation: nil,
			expected:     false,
		},
		{
			name: "installer never started",
			installation: &records.Installation{
				Runs: []records.Run{{Action: records.ActionInstall, Status: records.Failed, Target: target}},
			},
			expected: false,
		},
		{
			name: "install failed",
			installation: &records.Installation{
				LastAppliedRun: records.Run{Action: records.ActionInstall, Status: records.Failed, Target: target},
			},
			expected: true,
		},
		{
			name: "upgraded",
			installation: &records.Installation{
				LastAppliedRun: records.Run{Action: records.ActionUpgrade, Status: records.Succeeded, Target: target},
			},
			expected: true,
		},
		{
			name: "uninstall failed",
			installation: &records.Installation{
				LastAppliedRun: records.Run{Action: records.ActionUninstall, Status: records.Failed, Target: target},
			},
			expected: true,
		},
		{
			name: "uninstall canceled",
			installation: &records.Installation{
				LastAppliedRun: records.Run{Action: records.ActionUninstall, Status: records.Canceled, Target: target},
			},
			expected: true,
		},
		{
			name: "uninstalled",
			installation: &records.Installation{
				LastAppliedRun: records.Run{Action: records.ActionUninstall, Status: records.Succeeded, Target: target},
			},
			expected: false,
		},
		{
			name: "installed on no target",
			installation: &records.Installation{
				LastAppliedRun: records.Run{Action: records.ActionInstall, Status: records.Succeeded},
			},
			expected: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.installation.IsPresent(); got != tc.expected {
				t.Errorf("expected %v, got %v", tc.expected, got)
			}
		})
	}
}

func TestListOutputsWithoutValue(t *testing.T) {
	stackRecords := &records.StackRecords{
		Installations: map[string]*records.Installation{
			"api": {
				LastAppliedRun: records.Run{Action: records.ActionInstall},
				Outputs:        map[string]records.Output{"url": {LostRunID: "01"}},
			},
		},
	}
	if outputs := stackRecords.ListOutputs(); len(outputs) > 0 {
		t.Errorf("expected no output, as its value was lost, got %v", outputs)
	}
}
