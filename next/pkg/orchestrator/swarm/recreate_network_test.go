package swarm_test

import (
	"errors"
	"net/netip"
	"slices"
	"strings"
	"testing"

	api "github.com/moby/moby/api/types/swarm"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/labels"
	"github.com/sntns/nemo/next/pkg/target"
)

// newNetworkService returns a service of three replicas on two networks, the
// first of which is shop_default.
func newNetworkService(stackName, serviceName string) api.Service {
	replicas := uint64(3)
	return api.Service{
		ID: serviceName,
		Spec: api.ServiceSpec{
			Annotations: api.Annotations{
				Name: stackName + "_" + serviceName,
				Labels: map[string]string{
					labels.Stack:   stackName,
					labels.Service: serviceName,
					labels.Hash:    "4e",
				},
			},
			Mode: api.ServiceMode{Replicated: &api.ReplicatedService{Replicas: &replicas}},
			TaskTemplate: api.TaskSpec{
				Networks: []api.NetworkAttachmentConfig{{Target: "former"}, {Target: "other"}},
			},
		},
	}
}

// newAttachedContainer returns the task of a container that docker run put on a network.
func newAttachedContainer(networkID string) api.Task {
	return api.Task{
		NodeID: "n2",
		Spec: api.TaskSpec{
			NetworkAttachmentSpec: &api.NetworkAttachmentSpec{ContainerID: "0123456789abcdef0123456789abcdef"},
			Networks:              []api.NetworkAttachmentConfig{{Target: networkID}},
		},
	}
}

func TestInspectAttachedContainer(t *testing.T) {
	docker := &managerDocker{
		nodes:              []api.Node{{ID: "n2", Description: api.NodeDescription{Hostname: "vm2"}}},
		attachedContainers: []api.Task{newAttachedContainer("former"), newAttachedContainer("other")},
	}
	swarm := openManager(t, docker, nil)

	inspections, err := swarm.InspectNetworks(t.Context(), []target.Network{{Name: "shop_default"}})
	if err != nil {
		t.Fatal(err)
	}

	expectedAttachments := []target.Attachment{{Service: "container 0123456789ab on node vm2"}}
	if !slices.Equal(inspections[0].Attachments, expectedAttachments) {
		t.Errorf("expected %+v, got %+v", expectedAttachments, inspections[0].Attachments)
	}
}

func TestInspectUnsupportedNetwork(t *testing.T) {
	tests := map[string]target.Network{
		"enable_ipv4":                  {EnableIPv4: new(true)},
		"enable_ipv6":                  {EnableIPv6: new(true)},
		"ipam.config without a subnet": {IPAM: target.IPAM{Pools: []target.IPAMPool{{Gateway: netip.MustParseAddr("10.86.0.1")}}}},
		"aux_addresses": {IPAM: target.IPAM{Pools: []target.IPAMPool{{
			Subnet:             netip.MustParsePrefix("10.86.0.0/16"),
			AuxiliaryAddresses: map[string]netip.Addr{"router": netip.MustParseAddr("10.86.0.2")},
		}}}},
	}
	for setting, declaredNetwork := range tests {
		t.Run(setting, func(t *testing.T) {
			declaredNetwork.Name = "shop_back"
			swarm := openManager(t, &managerDocker{}, nil)

			inspections, err := swarm.InspectNetworks(t.Context(), []target.Network{declaredNetwork})
			if err != nil {
				t.Fatal(err)
			}

			unsupportedError := inspections[0].UnsupportedError
			expectedError := setting + " is not supported by Swarm"
			if !errors.Is(unsupportedError, errdefs.ErrUnsupported) || unsupportedError.Error() != expectedError {
				t.Errorf("expected the error %q, got %v", expectedError, unsupportedError)
			}
		})
	}
}

func TestRecreateNetwork(t *testing.T) {
	const stopWeb = "POST services/web/update shop_web replicas=0 on former on other"
	const detachWeb = "POST services/web/update shop_web replicas=0 on other"
	const restoreWeb = "POST services/web/update shop_web replicas=3 on former on other hash=4e"

	tests := []struct {
		name            string
		services        []api.Service
		containers      []api.Task
		failures        map[string]string
		expectedChanges []string
		expectedKind    error
		expectedErrors  []string
	}{
		{
			name:     "under the services of the stack",
			services: []api.Service{newNetworkService("shop", "web"), newNetworkService("shop", "api")},
			expectedChanges: []string{
				stopWeb,
				"POST services/api/update shop_api replicas=0 on former on other",
				detachWeb,
				"POST services/api/update shop_api replicas=0 on other",
				"DELETE networks/former",
				"POST networks/create sha256:2",
				"POST services/web/update shop_web replicas=3 on made-of-sha256:2 on other hash=4e",
				"POST services/api/update shop_api replicas=3 on made-of-sha256:2 on other hash=4e",
			},
		},
		{
			name:           "under a service of another stack",
			services:       []api.Service{newNetworkService("shop", "web"), newNetworkService("blog", "blog")},
			expectedKind:   errdefs.ErrConflict,
			expectedErrors: []string{"network shop_default is used by blog, which does not belong to stack shop"},
		},
		{
			name:           "under a container on another node",
			services:       []api.Service{newNetworkService("shop", "web")},
			containers:     []api.Task{newAttachedContainer("former")},
			expectedKind:   errdefs.ErrConflict,
			expectedErrors: []string{"network shop_default is used by container 0123456789ab on node vm2, which does not belong to stack shop"},
		},
		{
			name:       "under no container, but one is on another network",
			containers: []api.Task{newAttachedContainer("other")},
			expectedChanges: []string{
				"DELETE networks/former",
				"POST networks/create sha256:2",
			},
		},
		{
			name:            "a service that is not stopped",
			services:        []api.Service{newNetworkService("shop", "web")},
			failures:        map[string]string{stopWeb: "no leader"},
			expectedChanges: []string{stopWeb, restoreWeb},
			expectedErrors:  []string{"stopping shop_web: ", "no leader"},
		},
		{
			name:     "a service that Swarm changes meanwhile",
			services: []api.Service{newNetworkService("shop", "web")},
			failures: map[string]string{detachWeb: "rpc error: update out of sequence"},
			expectedChanges: []string{
				stopWeb,
				detachWeb,
				detachWeb,
				"DELETE networks/former",
				"POST networks/create sha256:2",
				"POST services/web/update shop_web replicas=3 on made-of-sha256:2 on other hash=4e",
			},
		},
		{
			name:            "a service that does not leave the network",
			services:        []api.Service{newNetworkService("shop", "web")},
			failures:        map[string]string{detachWeb: "no leader"},
			expectedChanges: []string{stopWeb, detachWeb, restoreWeb},
			expectedErrors:  []string{"disconnecting shop_web from network shop_default: ", "no leader"},
		},
		{
			name:            "a network that is not removed",
			services:        []api.Service{newNetworkService("shop", "web")},
			failures:        map[string]string{"DELETE networks/former": "network former is in use by task t1"},
			expectedChanges: []string{stopWeb, detachWeb, "DELETE networks/former", restoreWeb},
			expectedKind:    errdefs.ErrConflict,
			expectedErrors:  []string{"network shop_default is in use: "},
		},
		{
			name:     "a declaration that Swarm refuses",
			services: []api.Service{newNetworkService("shop", "web")},
			failures: map[string]string{"POST networks/create sha256:2": "no such driver"},
			expectedChanges: []string{
				stopWeb,
				detachWeb,
				"DELETE networks/former",
				"POST networks/create sha256:2",
				"POST networks/create sha256:1",
				"POST services/web/update shop_web replicas=3 on made-of-sha256:1 on other hash=4e",
			},
			expectedErrors: []string{"creating network shop_default: ", "no such driver"},
		},
		{
			name:     "a network that cannot be made any more",
			services: []api.Service{newNetworkService("shop", "web")},
			failures: map[string]string{
				"POST networks/create sha256:2": "no such driver",
				"POST networks/create sha256:1": "no address left",
			},
			expectedChanges: []string{
				stopWeb,
				detachWeb,
				"DELETE networks/former",
				"POST networks/create sha256:2",
				"POST networks/create sha256:1",
			},
			expectedErrors: []string{
				"the services of stack shop are stopped, because network shop_default could not be created again. Run nemo up to start them: ",
				"no such driver",
				"no address left",
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			docker := &managerDocker{
				nodes:              []api.Node{{ID: "n2", Description: api.NodeDescription{Hostname: "vm2"}}},
				services:           tc.services,
				attachedContainers: tc.containers,
				failures:           tc.failures,
			}
			swarm := openManager(t, docker, nil)

			err := swarm.RecreateNetwork(t.Context(), target.Network{Name: "shop_default", Hash: "sha256:2"})

			if !slices.Equal(docker.changes, tc.expectedChanges) {
				t.Errorf("expected the changes\n%s\ngot\n%s", strings.Join(tc.expectedChanges, "\n"), strings.Join(docker.changes, "\n"))
			}
			if len(tc.expectedErrors) == 0 && err != nil {
				t.Errorf("expected no error, got %v", err)
			}
			if tc.expectedKind != nil && !errors.Is(err, tc.expectedKind) {
				t.Errorf("expected %v, got %v", tc.expectedKind, err)
			}
			for _, expectedText := range tc.expectedErrors {
				if err == nil || !strings.Contains(err.Error(), expectedText) {
					t.Errorf("expected the error %q, got %v", expectedText, err)
				}
			}
		})
	}
}
