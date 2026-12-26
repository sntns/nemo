package docker_test

import (
	"testing"

	"github.com/sntns/nemo/next/pkg/docker"
)

func TestNanoCPUs(t *testing.T) {
	tests := []struct {
		cpus     float32
		expected int64
	}{
		{cpus: 0, expected: 0},
		{cpus: 0.1, expected: 100_000_000},
		{cpus: 0.333, expected: 333_000_000},
		{cpus: 0.5, expected: 500_000_000},
		{cpus: 1.5, expected: 1_500_000_000},
		{cpus: 16, expected: 16_000_000_000},
	}
	for _, tc := range tests {
		nanoCPUs := docker.NanoCPUs(tc.cpus)
		if nanoCPUs != tc.expected {
			t.Errorf("%v CPUs: expected %d, got %d", tc.cpus, tc.expected, nanoCPUs)
		}
	}
}
