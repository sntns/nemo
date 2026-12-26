package compose

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"

	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/installer"
	"github.com/sntns/nemo/next/pkg/installer/compose/convert"
	"github.com/sntns/nemo/next/pkg/labels"
)

// newBackProject returns a project whose network back belongs to the bundle.
func newBackProject(change func(back *types.NetworkConfig)) *installer.Project {
	return newWebProject(func(web *types.ServiceConfig, composeProject *types.Project) {
		back := types.NetworkConfig{Name: "shop_back", Driver: "bridge"}
		change(&back)
		composeProject.Networks = types.Networks{"back": back}
		web.Networks = map[string]*types.ServiceNetworkConfig{"back": nil}
	})
}

func newBackNetwork(t *testing.T, project *installer.Project) network.Summary {
	t.Helper()
	specs, err := newInstallationSpecs(project)
	if err != nil {
		t.Fatal(err)
	}
	return network.Summary{Network: network.Network{
		ID:     "4f2a",
		Name:   "shop_back",
		Driver: specs.networks[0].Options.Driver,
		Labels: specs.networks[0].Options.Labels,
	}}
}

func TestInstallNetworks(t *testing.T) {
	const webContainerID = "0000000000000000000000000000web0"
	const adminContainerID = "00000000000000000000000000admin0"
	const otherContainerID = "00000000000000000000000000other0"
	webContainer := container.Summary{
		ID:     webContainerID,
		Names:  []string{"/shop-web-1"},
		Labels: map[string]string{labels.Stack: "shop", labels.Installation: "site"},
	}
	adminContainer := container.Summary{
		ID:     adminContainerID,
		Names:  []string{"/shop-admin-1"},
		Labels: map[string]string{labels.Stack: "shop", labels.Installation: "admin"},
	}
	otherContainer := container.Summary{
		ID:    otherContainerID,
		Names: []string{"/backup"},
	}
	installedProject := newBackProject(func(*types.NetworkConfig) {})
	installedNetwork := newBackNetwork(t, installedProject)
	networkWithoutHash := newBackNetwork(t, installedProject)
	networkWithoutHash.Labels = labels.Merge(networkWithoutHash.Labels)
	delete(networkWithoutHash.Labels, labels.Hash)
	networkOfNemo := newBackNetwork(t, installedProject)
	networkOfNemo.Labels = map[string]string{labels.Stack: "shop", labels.Hash: "sha256:1"}

	testCases := map[string]struct {
		existingNetwork     network.Summary
		change              func(back *types.NetworkConfig)
		containers          []container.Summary
		createNetworkErrors []error
		expectedError       string
		expectedCalls       []string
	}{
		"the same declaration": {
			existingNetwork: installedNetwork,
			change:          func(*types.NetworkConfig) {},
			containers:      []container.Summary{webContainer, otherContainer},
			expectedCalls:   nil,
		},
		"another declaration": {
			existingNetwork: installedNetwork,
			change:          func(back *types.NetworkConfig) { back.Internal = true },
			containers:      []container.Summary{webContainer, adminContainer},
			expectedCalls: []string{
				"disconnect " + webContainerID + " from shop_back",
				"disconnect " + adminContainerID + " from shop_back",
				"remove network 4f2a",
				"create network shop_back bridge",
				"connect " + adminContainerID + " to new as admin",
			},
		},
		"another declaration, and a container outside the stack": {
			existingNetwork: installedNetwork,
			change:          func(back *types.NetworkConfig) { back.Internal = true },
			containers:      []container.Summary{webContainer, otherContainer},
			expectedError:   "the declaration of network shop_back changed, but the network cannot be recreated because container backup, which does not belong to stack shop, uses it: disconnect the container from the network, then try again",
			expectedCalls:   nil,
		},
		"another declaration, which Docker refuses": {
			existingNetwork:     installedNetwork,
			change:              func(back *types.NetworkConfig) { back.Driver = "macvlan" },
			containers:          []container.Summary{webContainer, adminContainer},
			createNetworkErrors: []error{errors.New("no such driver")},
			expectedError:       "creating network shop_back: no such driver",
			expectedCalls: []string{
				"disconnect " + webContainerID + " from shop_back",
				"disconnect " + adminContainerID + " from shop_back",
				"remove network 4f2a",
				"create network shop_back macvlan",
				"create network shop_back bridge",
				"connect " + webContainerID + " to new as web",
				"connect " + adminContainerID + " to new as admin",
			},
		},
		"a network of an earlier gill": {
			existingNetwork: networkWithoutHash,
			change:          func(back *types.NetworkConfig) { back.Internal = true },
			containers:      []container.Summary{webContainer},
			expectedCalls:   nil,
		},
		"a network that nemo created": {
			existingNetwork: networkOfNemo,
			change:          func(back *types.NetworkConfig) { back.Internal = true },
			containers:      []container.Summary{webContainer},
			expectedCalls:   nil,
		},
	}
	for name, testCase := range testCases {
		t.Run(name, func(t *testing.T) {
			dockerEngine := &fakeDocker{
				networks:            []network.Summary{testCase.existingNetwork},
				containers:          testCase.containers,
				createNetworkErrors: testCase.createNetworkErrors,
				inspectedContainers: map[string]container.InspectResponse{
					webContainerID: {
						NetworkSettings: &container.NetworkSettings{
							Networks: map[string]*network.EndpointSettings{
								"shop_back": {Aliases: []string{"web"}, NetworkID: "4f2a"},
							},
						},
					},
					adminContainerID: {
						NetworkSettings: &container.NetworkSettings{
							Networks: map[string]*network.EndpointSettings{
								"shop_back": {Aliases: []string{"admin"}, NetworkID: "4f2a"},
							},
						},
					},
				},
			}
			deployer := newDeployer(dockerEngine, event.Discard)
			project := newBackProject(testCase.change)
			specs, err := newInstallationSpecs(project)
			if err != nil {
				t.Fatal(err)
			}

			err = deployer.checkNetworks(t.Context(), project, specs.networks)
			if err == nil {
				err = deployer.createNetworks(t.Context(), project, specs.networks)
			}

			errorText := ""
			if err != nil {
				errorText = err.Error()
			}
			if errorText != testCase.expectedError {
				t.Errorf("expected the error %q, got %q", testCase.expectedError, errorText)
			}
			if !slices.Equal(dockerEngine.calls, testCase.expectedCalls) {
				t.Errorf("expected the calls:\n%s\ngot:\n%s", strings.Join(testCase.expectedCalls, "\n"), strings.Join(dockerEngine.calls, "\n"))
			}
		})
	}
}

// Two installations of a stack may declare the same network. Their labels are not a
// part of the declaration.
func TestNetworkHashOfTwoInstallations(t *testing.T) {
	siteNetwork := newBackNetwork(t, newBackProject(func(*types.NetworkConfig) {}))
	adminProject := newBackProject(func(*types.NetworkConfig) {})
	adminProject.Name = "admin"
	adminProject.Bundle = "admin"
	adminNetwork := newBackNetwork(t, adminProject)

	if siteNetwork.Labels[labels.Hash] == "" {
		t.Fatal("expected the network to have a hash")
	}
	if siteNetwork.Labels[labels.Hash] != adminNetwork.Labels[labels.Hash] {
		t.Errorf("expected the same hash, got %s and %s", siteNetwork.Labels[labels.Hash], adminNetwork.Labels[labels.Hash])
	}
}

// Podman gives the name of a network as its ID: only a new list of the containers
// shows that one of them is not on the network that was recreated.
func TestInstallAfterRecreatedNetwork(t *testing.T) {
	const webContainerID = "0000000000000000000000000000web0"
	installedNetwork := newBackNetwork(t, newBackProject(func(*types.NetworkConfig) {}))
	project := newBackProject(func(back *types.NetworkConfig) { back.Internal = true })
	project.ServiceLevels = [][]string{{"web"}}
	dockerEngine := &fakeDocker{
		networks: []network.Summary{installedNetwork},
		containers: []container.Summary{
			{
				ID:    webContainerID,
				State: container.StateRunning,
				Labels: map[string]string{
					labels.Stack:        "shop",
					labels.Installation: "site",
					labels.Service:      "web",
					labels.Hash:         newWebService(t, project).Hash,
					convert.NumberLabel: "1",
				},
				NetworkSettings: &container.NetworkSettingsSummary{
					Networks: map[string]*network.EndpointSettings{
						"shop_back": {NetworkID: "shop_back"},
					},
				},
			},
		},
	}
	deployer := newDeployer(dockerEngine, event.Discard)

	// The new container never starts in this fake, so the install fails: only the
	// requests before the wait matter here.
	_ = deployer.Install(t.Context(), project)

	if dockerEngine.count("create 0000") != 1 {
		t.Errorf("expected another container for web, got the calls:\n%s", strings.Join(dockerEngine.calls, "\n"))
	}
}
