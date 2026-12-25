package labels_test

import (
	"maps"
	"testing"

	"github.com/sntns/nemo/next/pkg/labels"
)

// If a label changes, nemo does not find what a previous version installed.
func TestLabelNames(t *testing.T) {
	tests := []struct {
		label    string
		expected string
	}{
		{label: labels.Stack, expected: "io.nemo.stack"},
		{label: labels.Installation, expected: "io.nemo.installation"},
		{label: labels.Bundle, expected: "io.nemo.bundle"},
		{label: labels.Version, expected: "io.nemo.version"},
		{label: labels.Orchestrator, expected: "io.nemo.orchestrator"},
		{label: labels.Revision, expected: "io.nemo.revision"},
		{label: labels.Service, expected: "io.nemo.service"},
		{label: labels.Hash, expected: "io.nemo.hash"},
		{label: labels.Config, expected: "io.nemo.config"},
		{label: labels.Secret, expected: "io.nemo.secret"},
		{label: labels.Run, expected: "io.nemo.run"},
		{label: labels.RunStack, expected: "io.nemo.run-stack"},
		{label: labels.RunTarget, expected: "io.nemo.run-target"},
		{label: labels.RunAction, expected: "io.nemo.run-action"},
		{label: labels.RunModifies, expected: "io.nemo.run-modifies"},
		{label: labels.RunPrevious, expected: "io.nemo.run-previous"},
	}
	for _, tc := range tests {
		t.Run(tc.expected, func(t *testing.T) {
			if tc.label != tc.expected {
				t.Errorf("expected %q, got %q", tc.expected, tc.label)
			}
		})
	}
}

func TestMerge(t *testing.T) {
	serviceLabels := map[string]string{"team": "web", "io.nemo.stack": "mine"}
	stackLabels := map[string]string{"io.nemo.stack": "shop"}

	mergedLabels := labels.Merge(serviceLabels, nil, stackLabels)

	expectedLabels := map[string]string{"team": "web", "io.nemo.stack": "shop"}
	if !maps.Equal(mergedLabels, expectedLabels) {
		t.Errorf("expected %q, got %q", expectedLabels, mergedLabels)
	}
	if serviceLabels["io.nemo.stack"] != "mine" {
		t.Errorf("the labels given are changed: %q", serviceLabels)
	}
}

func TestNewRunLabels(t *testing.T) {
	tests := []struct {
		name      string
		runLabels map[string]string
		expected  map[string]string
	}{
		{
			name: "run that modifies and follows another",
			runLabels: labels.NewRunLabels(labels.RunDescription{
				Stack:         "shop",
				Installation:  "api",
				RunID:         "01B",
				Target:        "swarm k2x9",
				Action:        "upgrade",
				Modifies:      true,
				PreviousRunID: "01A",
			}),
			expected: map[string]string{
				"io.nemo.installation": "api",
				"io.nemo.run":          "01B",
				"io.nemo.run-stack":    "shop",
				"io.nemo.run-target":   "c70dc4d2bf67248d979c84680015ac24",
				"io.nemo.run-action":   "upgrade",
				"io.nemo.run-modifies": "true",
				"io.nemo.run-previous": "01A",
			},
		},
		{
			name: "run that modifies nothing",
			runLabels: labels.NewRunLabels(labels.RunDescription{
				Stack:        "shop",
				Installation: "api",
				RunID:        "01B",
				Target:       "swarm k2x9",
				Action:       "io.cnab.status",
			}),
			expected: map[string]string{
				"io.nemo.installation": "api",
				"io.nemo.run":          "01B",
				"io.nemo.run-stack":    "shop",
				"io.nemo.run-target":   "c70dc4d2bf67248d979c84680015ac24",
				"io.nemo.run-action":   "io.cnab.status",
				"io.nemo.run-modifies": "false",
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if !maps.Equal(tc.runLabels, tc.expected) {
				t.Errorf("expected %q, got %q", tc.expected, tc.runLabels)
			}
		})
	}
}
