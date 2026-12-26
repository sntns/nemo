package swarm

import (
	"testing"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/moby/moby/api/types/network"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/installer"
	"github.com/sntns/nemo/next/pkg/labels"
)

// newBackProject returns a project whose network back belongs to the bundle.
func newBackProject(installationName string, isInternal bool) *installer.Project {
	return newWebProject(installationName, func(web *types.ServiceConfig, composeProject *types.Project) {
		web.Networks = map[string]*types.ServiceNetworkConfig{"back": nil}
		composeProject.Networks = types.Networks{"back": {Name: "shop_back", Internal: isInternal}}
	})
}

// Swarm cannot change a network, and the services of the stack are on it.
func TestCheckNetworksWithAnotherDeclaration(t *testing.T) {
	installedLabels := newSpecs(t, newBackProject("site", false)).networks[0].Options.Labels
	labelsWithoutHash := labels.Merge(installedLabels)
	delete(labelsWithoutHash, labels.Hash)

	testCases := map[string]struct {
		existingLabels map[string]string
		project        *installer.Project
		expectedError  string
	}{
		"the same declaration": {
			existingLabels: installedLabels,
			project:        newBackProject("site", false),
		},
		"the same declaration, in another installation": {
			existingLabels: installedLabels,
			project:        newBackProject("admin", false),
		},
		"another declaration": {
			existingLabels: installedLabels,
			project:        newBackProject("site", true),
			expectedError:  "network shop_back already exists with different options: restore the previous options in the bundle, or uninstall the installations that use the network",
		},
		"a network of an earlier gill": {
			existingLabels: labelsWithoutHash,
			project:        newBackProject("site", true),
		},
		"a network that nemo created": {
			existingLabels: map[string]string{labels.Stack: "shop", labels.Hash: "sha256:1"},
			project:        newBackProject("site", true),
		},
	}
	for name, testCase := range testCases {
		t.Run(name, func(t *testing.T) {
			dockerEngine := &fakeDocker{
				networks: []network.Summary{
					{Network: network.Network{ID: "4f2a", Name: "shop_back", Labels: testCase.existingLabels}},
				},
			}
			deployer := newDeployer(dockerEngine, event.Discard)

			err := deployer.checkNetworks(t.Context(), testCase.project, newSpecs(t, testCase.project).networks)

			if testCase.expectedError == "" {
				require.NoError(t, err)
				return
			}
			assert.EqualError(t, err, testCase.expectedError)
		})
	}
}
