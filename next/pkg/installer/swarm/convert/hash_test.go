package convert_test

import (
	"testing"

	"github.com/moby/moby/api/types/swarm"

	"github.com/sntns/nemo/next/pkg/installer/swarm/convert"
	"github.com/sntns/nemo/next/pkg/labels"
)

func TestHashService(t *testing.T) {
	tests := []struct {
		name     string
		change   func(spec *swarm.ServiceSpec)
		expected bool
	}{
		{
			name:     "another revision",
			change:   func(spec *swarm.ServiceSpec) { spec.Labels[labels.Revision] = "02" },
			expected: true,
		},
		{
			name:     "another version",
			change:   func(spec *swarm.ServiceSpec) { spec.Labels[labels.Version] = "1.1.0" },
			expected: true,
		},
		{
			name:     "the label of the hash itself",
			change:   func(spec *swarm.ServiceSpec) { spec.Labels[labels.Hash] = "abc" },
			expected: true,
		},
		{
			name:     "another label",
			change:   func(spec *swarm.ServiceSpec) { spec.Labels["team"] = "web" },
			expected: false,
		},
		{
			name:     "another image",
			change:   func(spec *swarm.ServiceSpec) { spec.TaskTemplate.ContainerSpec.Image = "nginx:1.28" },
			expected: false,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			spec := &swarm.ServiceSpec{
				Annotations: swarm.Annotations{
					Name:   "shop_web",
					Labels: map[string]string{labels.Stack: "shop"},
				},
				TaskTemplate: swarm.TaskSpec{
					ContainerSpec: &swarm.ContainerSpec{Image: "nginx:1.27"},
				},
			}
			initialHash, err := convert.HashService(spec)
			if err != nil {
				t.Fatal(err)
			}

			tc.change(spec)

			changedHash, err := convert.HashService(spec)
			if err != nil {
				t.Fatal(err)
			}
			isSame := changedHash == initialHash
			if isSame != tc.expected {
				t.Errorf("expected the same hash: %t, got %t", tc.expected, isSame)
			}
		})
	}
}
