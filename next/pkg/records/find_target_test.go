package records_test

import (
	"errors"
	"testing"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/records"
)

func TestFindTarget(t *testing.T) {
	swarmK2X9 := records.TargetID{Kind: "swarm", ID: "k2x9"}
	swarmP7Q1 := records.TargetID{Kind: "swarm", ID: "p7q1"}
	stackRecords := &records.StackRecords{
		Name: "shop",
		Installations: map[string]*records.Installation{
			"api":    newInstallation(swarmK2X9, "1"),
			"bucket": newInstallation(records.TargetID{}, "1"),
		},
	}
	stackRecords.SelectTarget(swarmP7Q1)
	stackRecords.Installations["api"] = newInstallation(swarmP7Q1, "1")

	tests := []struct {
		name             string
		expectedTargetID records.TargetID
		expectedError    string
	}{
		{name: "swarm k2x9", expectedTargetID: swarmK2X9},
		{name: "swarm:p7q1", expectedTargetID: swarmP7Q1},
		{name: "swarm p", expectedTargetID: swarmP7Q1},
		{
			name:          "swarm z",
			expectedError: "stack shop has no target named swarm z: its targets are swarm k2x9 and swarm p7q1",
		},
		{
			name:          "swarm",
			expectedError: "swarm is the start of the names of 2 targets of stack shop: its targets are swarm k2x9 and swarm p7q1",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			targetID, err := stackRecords.FindTarget(tc.name)
			if tc.expectedError != "" {
				if !errors.Is(err, errdefs.ErrNotFound) || err.Error() != tc.expectedError {
					t.Fatalf("expected an ErrNotFound with %q, got %v", tc.expectedError, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if targetID != tc.expectedTargetID {
				t.Errorf("expected %s, got %s", tc.expectedTargetID, targetID)
			}
		})
	}

	t.Run("a stack that is on no target", func(t *testing.T) {
		stackRecords := &records.StackRecords{Name: "shop"}
		_, err := stackRecords.FindTarget("swarm z")
		const expectedError = "stack shop has no target named swarm z, because it is on no target"
		if !errors.Is(err, errdefs.ErrNotFound) || err.Error() != expectedError {
			t.Errorf("expected an ErrNotFound with %q, got %v", expectedError, err)
		}
	})
}
