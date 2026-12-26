package swarm

import (
	"testing"

	"github.com/moby/moby/api/types/swarm"
	"github.com/stretchr/testify/assert"

	"github.com/sntns/nemo/next/pkg/labels"
)

func TestFindChangedField(t *testing.T) {
	testCases := map[string]struct {
		change   func(*swarm.ServiceSpec)
		expected string
	}{
		"what says who made it, and how often it was restarted": {
			change: func(serviceSpec *swarm.ServiceSpec) {
				serviceSpec.TaskTemplate.ForceUpdate = 4
				serviceSpec.Labels[labels.Revision] = "02"
			},
			expected: "",
		},
		"another image": {
			change: func(serviceSpec *swarm.ServiceSpec) {
				serviceSpec.TaskTemplate.ContainerSpec.Image = "nginx:2"
			},
			expected: "image",
		},
		"more replicas": {
			change: func(serviceSpec *swarm.ServiceSpec) {
				replicas := uint64(5)
				serviceSpec.Mode.Replicated.Replicas = &replicas
			},
			expected: "replicas",
		},
		"another label": {
			change: func(serviceSpec *swarm.ServiceSpec) {
				serviceSpec.Labels["team"] = "site"
			},
			expected: "labels",
		},
		"a limit that the project does not have": {
			change: func(serviceSpec *swarm.ServiceSpec) {
				serviceSpec.TaskTemplate.Resources = &swarm.ResourceRequirements{
					Limits: &swarm.Limit{MemoryBytes: 64 << 20},
				}
			},
			expected: "memorybytes",
		},
	}
	for name, testCase := range testCases {
		t.Run(name, func(t *testing.T) {
			specs := newSpecs(t, newWebProject("site", nil))
			existingSpec := *newSpecs(t, newWebProject("site", nil)).services["web"]
			testCase.change(&existingSpec)
			applySwarmChanges(&existingSpec)
			assert.Equal(t, testCase.expected, findChangedField(specs, "web", existingSpec, nil))
		})
	}
}

// io.cnab.status is not given the content of the secrets.
func TestFindChangedFieldWithSecrets(t *testing.T) {
	existingSpec := *newSpecs(t, newWebProject("site", addSecret("one"))).services["web"]
	applySwarmChanges(&existingSpec)

	sameSecretSpecs := newSpecs(t, newWebProject("site", addSecret("one")))
	assert.Empty(t, findChangedField(sameSecretSpecs, "web", existingSpec, nil), "the same content")

	missingSecretSpecs := newSpecs(t, newWebProject("site", addMissingSecret))
	assert.Empty(t, findChangedField(missingSecretSpecs, "web", existingSpec, nil), "a content that is missing")

	otherSecretSpecs := newSpecs(t, newWebProject("site", addSecret("two")))
	assert.Equal(t, "secrets", findChangedField(otherSecretSpecs, "web", existingSpec, nil), "another content")

	noSecretSpecs := newSpecs(t, newWebProject("site", nil))
	assert.Equal(t, "secrets", findChangedField(noSecretSpecs, "web", existingSpec, nil), "a secret that the project does not have")
}
