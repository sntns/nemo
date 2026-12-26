package docker_test

import (
	"testing"

	"github.com/sntns/nemo/next/pkg/docker"
)

func TestHasLabels(t *testing.T) {
	installationLabels := map[string]string{
		"io.nemo.stack":        "shop",
		"io.nemo.orchestrator": "compose",
	}
	tests := []struct {
		name         string
		objectLabels map[string]string
		expected     bool
	}{
		{
			name: "all the labels, and another one",
			objectLabels: map[string]string{
				"io.nemo.stack":        "shop",
				"io.nemo.orchestrator": "compose",
				"other":                "x",
			},
			expected: true,
		},
		{
			name: "the same stack, on the other orchestrator",
			objectLabels: map[string]string{
				"io.nemo.stack":        "shop",
				"io.nemo.orchestrator": "swarm",
			},
			expected: false,
		},
		{
			name:         "no label",
			objectLabels: nil,
			expected:     false,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			owned := docker.HasLabels(tc.objectLabels, installationLabels)
			if owned != tc.expected {
				t.Errorf("expected %t, got %t", tc.expected, owned)
			}
		})
	}
}

func TestNewNotOwnedError(t *testing.T) {
	err := docker.NewNotOwnedError("network", "shop_default", "shop")

	expectedError := "network shop_default already exists but does not belong to stack shop: remove it, or give another name to the network of the bundle"
	if err.Error() != expectedError {
		t.Errorf("expected %q, got %q", expectedError, err)
	}
}
