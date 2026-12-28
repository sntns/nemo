package orchestratortest

import (
	"errors"
	"net/netip"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/labels"
	"github.com/sntns/nemo/next/pkg/orchestrator"
	"github.com/sntns/nemo/next/pkg/target"
)

// testNetworks checks an orchestrator.NetworkManager. testVolumes has the same
// cases for the volumes.
func testNetworks(t *testing.T, newHarness func(t *testing.T) Harness) {
	network := target.Network{Name: "shop_default", Hash: "sha256:4e"}
	changedNetwork := target.Network{Name: "shop_default", Hash: "sha256:4f", Internal: true}
	stackService := target.Attachment{Stack: "shop", Installation: "api", Service: "web"}
	otherStackService := target.Attachment{Stack: "blog", Installation: "blog", Service: "blog"}

	t.Run("create, inspect, list and remove", func(t *testing.T) {
		harness := newHarness(t)
		networkManager := harness.Open("shop").(orchestrator.NetworkManager)
		otherNetworkManager := harness.Open("blog").(orchestrator.NetworkManager)

		inspection := inspectNetwork(t, networkManager, network)
		if inspection.Exists {
			t.Fatalf("expected no network before its creation, got %+v", inspection)
		}

		if err := networkManager.CreateNetwork(t.Context(), network); err != nil {
			t.Fatal(err)
		}
		inspection = inspectNetwork(t, networkManager, network)
		if !inspection.Exists || !inspection.OwnedByStack {
			t.Fatalf("expected a network of the stack after its creation, got %+v", inspection)
		}
		if inspection.ID == "" {
			t.Error("expected an ID")
		}
		if inspection.Network.Name != network.Name {
			t.Errorf("expected the name %q, got %q", network.Name, inspection.Network.Name)
		}
		if inspection.Network.Hash != network.Hash {
			t.Errorf("expected the hash %q, got %q", network.Hash, inspection.Network.Hash)
		}
		checkNetworkList(t, networkManager, []target.NetworkSummary{{Name: network.Name}})
		checkNetworkList(t, otherNetworkManager, nil)

		err := networkManager.CreateNetwork(t.Context(), network)
		if !errors.Is(err, errdefs.ErrAlreadyExists) {
			t.Fatalf("expected ErrAlreadyExists for a second creation, got %v", err)
		}

		if err := networkManager.RemoveNetwork(t.Context(), network.Name); err != nil {
			t.Fatal(err)
		}
		inspection = inspectNetwork(t, networkManager, network)
		if inspection.Exists {
			t.Fatalf("expected no network after its removal, got %+v", inspection)
		}
		checkNetworkList(t, networkManager, nil)
		if err := networkManager.RemoveNetwork(t.Context(), network.Name); err != nil {
			t.Fatalf("expected a second removal to succeed, got %v", err)
		}
	})

	t.Run("defaults of the target", func(t *testing.T) {
		networkManager := newHarness(t).Open("shop").(orchestrator.NetworkManager)
		if err := networkManager.CreateNetwork(t.Context(), network); err != nil {
			t.Fatal(err)
		}
		inspection := inspectNetwork(t, networkManager, network)
		if inspection.Network.Driver != "" {
			t.Errorf("expected no driver, because the declaration has none, got %q", inspection.Network.Driver)
		}
		if len(inspection.Network.Options) > 0 {
			t.Errorf("expected no option, because the declaration has none, got %v", inspection.Network.Options)
		}
		if inspection.Network.Internal {
			t.Error("expected a network that is not internal")
		}
		if inspection.Network.EnableIPv4 != nil || inspection.Network.EnableIPv6 != nil || !reflect.DeepEqual(inspection.Network.IPAM, target.IPAM{}) {
			t.Errorf("expected no address setting, because the declaration has none, got %+v", inspection.Network)
		}
		if len(inspection.Network.Labels) > 0 {
			t.Errorf("expected no label, because the declaration has none, got %v", inspection.Network.Labels)
		}
	})

	t.Run("the settings of the declaration", func(t *testing.T) {
		networkManager := newHarness(t).Open("shop").(orchestrator.NetworkManager)
		declaredNetwork := target.Network{
			Name:       "shop_default",
			Hash:       "sha256:4e",
			Internal:   true,
			Attachable: true,
			IPAM: target.IPAM{
				Pools: []target.IPAMPool{
					{
						Subnet:  netip.MustParsePrefix("10.86.0.0/16"),
						IPRange: netip.MustParsePrefix("10.86.4.0/24"),
						Gateway: netip.MustParseAddr("10.86.4.1"),
					},
				},
			},
			Options: map[string]string{"com.docker.network.driver.mtu": "1400"},
			Labels: map[string]string{
				"team": "shop",
				// The labels of nemo win over those of the declaration.
				labels.Stack: "blog",
			},
		}
		if err := networkManager.CreateNetwork(t.Context(), declaredNetwork); err != nil {
			t.Fatal(err)
		}
		inspection := inspectNetworkWithAddresses(t, networkManager, declaredNetwork)
		if !inspection.OwnedByStack {
			t.Error("expected a network of the stack, whatever the labels of its declaration")
		}
		expectedNetwork := declaredNetwork
		expectedNetwork.Labels = map[string]string{"team": "shop"}
		if !reflect.DeepEqual(inspection.Network, expectedNetwork) {
			t.Errorf("expected the network as it is declared:\n%+v\ngot\n%+v", expectedNetwork, inspection.Network)
		}
	})

	t.Run("a subnet alone", func(t *testing.T) {
		networkManager := newHarness(t).Open("shop").(orchestrator.NetworkManager)
		declaredNetwork := target.Network{
			Name: "shop_default",
			Hash: "sha256:4e",
			IPAM: target.IPAM{Pools: []target.IPAMPool{{Subnet: netip.MustParsePrefix("10.86.0.0/16")}}},
		}
		if err := networkManager.CreateNetwork(t.Context(), declaredNetwork); err != nil {
			t.Fatal(err)
		}
		inspection := inspectNetworkWithAddresses(t, networkManager, declaredNetwork)
		if !reflect.DeepEqual(inspection.Network.IPAM, declaredNetwork.IPAM) {
			t.Errorf("expected no address that the target chose, got %+v", inspection.Network.IPAM)
		}
	})

	t.Run("inspect several", func(t *testing.T) {
		harness := newHarness(t)
		networkManager := harness.Open("shop").(orchestrator.NetworkManager)
		if err := networkManager.CreateNetwork(t.Context(), network); err != nil {
			t.Fatal(err)
		}
		harness.AddInstallationNetwork("", "", target.Network{Name: "shop_edge"})

		inspections, err := networkManager.InspectNetworks(t.Context(), []target.Network{
			{Name: "shop_back"},
			network,
			{Name: "shop_edge"},
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(inspections) != 3 {
			t.Fatalf("expected 3 inspections, got %d", len(inspections))
		}
		if inspections[0].Exists {
			t.Errorf("expected the first network to be missing, got %+v", inspections[0])
		}
		if !inspections[1].Exists || !inspections[1].OwnedByStack {
			t.Errorf("expected the second network to be the one of the stack, got %+v", inspections[1])
		}
		if !inspections[2].Exists || inspections[2].OwnedByStack {
			t.Errorf("expected the third network to exist, and not to be of the stack, got %+v", inspections[2])
		}
	})

	t.Run("a network of the user", func(t *testing.T) {
		harness := newHarness(t)
		networkManager := harness.Open("shop").(orchestrator.NetworkManager)
		harness.AddInstallationNetwork("", "", network)

		inspection := inspectNetwork(t, networkManager, network)
		if !inspection.Exists || inspection.OwnedByStack {
			t.Fatalf("expected a network that is not of the stack, got %+v", inspection)
		}
		checkNetworkList(t, networkManager, nil)

		err := networkManager.RemoveNetwork(t.Context(), network.Name)
		if !errors.Is(err, errdefs.ErrPrecondition) {
			t.Fatalf("expected ErrPrecondition for its removal, got %v", err)
		}
		err = networkManager.CreateNetwork(t.Context(), network)
		if !errors.Is(err, errdefs.ErrAlreadyExists) {
			t.Fatalf("expected ErrAlreadyExists for its creation, got %v", err)
		}
	})

	t.Run("a network of an installer", func(t *testing.T) {
		harness := newHarness(t)
		networkManager := harness.Open("shop").(orchestrator.NetworkManager)
		harness.AddInstallationNetwork("shop", "api", target.Network{Name: "shop_back"})
		checkNetworkList(t, networkManager, []target.NetworkSummary{{Name: "shop_back", Installation: "api"}})
	})

	t.Run("recreate under the services of the stack", func(t *testing.T) {
		harness := newHarness(t)
		networkManager := harness.Open("shop").(orchestrator.NetworkManager)
		if err := networkManager.CreateNetwork(t.Context(), network); err != nil {
			t.Fatal(err)
		}
		harness.StartServiceOnNetwork(network.Name, stackService)
		formerInspection := inspectNetwork(t, networkManager, network)
		if !slices.Equal(formerInspection.Attachments, []target.Attachment{stackService}) {
			t.Fatalf("expected the service of the stack on the network, got %+v", formerInspection.Attachments)
		}

		if err := networkManager.RecreateNetwork(t.Context(), changedNetwork); err != nil {
			t.Fatal(err)
		}
		inspection := inspectNetwork(t, networkManager, changedNetwork)
		if !inspection.Exists || !inspection.OwnedByStack {
			t.Fatalf("expected a network of the stack, got %+v", inspection)
		}
		if inspection.Network.Hash != changedNetwork.Hash {
			t.Errorf("expected the hash %q, got %q", changedNetwork.Hash, inspection.Network.Hash)
		}
		isSameNetwork := inspection.ID == formerInspection.ID
		if isSameNetwork != harness.UpdatesNetworksInPlace {
			t.Errorf("expected the network to keep its ID: %t, got the ID %q, then %q", harness.UpdatesNetworksInPlace, formerInspection.ID, inspection.ID)
		}
		if !slices.Equal(inspection.Attachments, formerInspection.Attachments) {
			t.Errorf("expected the same services on the network, %+v, got %+v", formerInspection.Attachments, inspection.Attachments)
		}
	})

	t.Run("recreate with a declaration that the target refuses", func(t *testing.T) {
		harness := newHarness(t)
		if harness.UpdatesNetworksInPlace {
			t.Skip("this target changes a network while services use it")
		}
		networkManager := harness.Open("shop").(orchestrator.NetworkManager)
		if err := networkManager.CreateNetwork(t.Context(), network); err != nil {
			t.Fatal(err)
		}
		harness.StartServiceOnNetwork(network.Name, stackService)

		refusedNetwork := changedNetwork
		refusedNetwork.Driver = UnknownDriver
		if err := networkManager.RecreateNetwork(t.Context(), refusedNetwork); err == nil {
			t.Fatal("expected an error, because no target has this driver")
		}
		inspection := inspectNetwork(t, networkManager, network)
		if !inspection.Exists || !inspection.OwnedByStack {
			t.Fatalf("expected a network of the stack, got %+v", inspection)
		}
		if inspection.Network.Hash != network.Hash {
			t.Errorf("expected the former hash %q, got %q", network.Hash, inspection.Network.Hash)
		}
		if inspection.Network.Driver != "" {
			t.Errorf("expected no driver, because the declaration has none, got %q", inspection.Network.Driver)
		}
		if inspection.Network.Internal {
			t.Error("expected a network that is not internal")
		}
		if !slices.Equal(inspection.Attachments, []target.Attachment{stackService}) {
			t.Errorf("expected the service of the stack on the network, got %+v", inspection.Attachments)
		}
	})

	t.Run("recreate and remove a network that another stack uses", func(t *testing.T) {
		harness := newHarness(t)
		if harness.UpdatesNetworksInPlace {
			t.Skip("this target changes a network while services use it")
		}
		networkManager := harness.Open("shop").(orchestrator.NetworkManager)
		if err := networkManager.CreateNetwork(t.Context(), network); err != nil {
			t.Fatal(err)
		}
		harness.StartServiceOnNetwork(network.Name, stackService)
		harness.StartServiceOnNetwork(network.Name, otherStackService)
		formerInspection := inspectNetwork(t, networkManager, network)

		err := networkManager.RecreateNetwork(t.Context(), changedNetwork)
		if !errors.Is(err, errdefs.ErrConflict) {
			t.Fatalf("expected ErrConflict for its recreation, got %v", err)
		}
		inspection := inspectNetwork(t, networkManager, network)
		if inspection.ID != formerInspection.ID {
			t.Errorf("expected the network to keep its ID %q, got %q", formerInspection.ID, inspection.ID)
		}
		if inspection.Network.Hash != network.Hash {
			t.Errorf("expected the former hash %q, got %q", network.Hash, inspection.Network.Hash)
		}
		if len(inspection.Attachments) != 2 {
			t.Errorf("expected two services on the network, got %+v", inspection.Attachments)
		}
		if !slices.Contains(inspection.Attachments, stackService) {
			t.Errorf("expected the service of the stack on the network, got %+v", inspection.Attachments)
		}
		if !slices.Contains(inspection.Attachments, otherStackService) {
			t.Errorf("expected the service of the other stack on the network, got %+v", inspection.Attachments)
		}

		err = networkManager.RemoveNetwork(t.Context(), network.Name)
		if !errors.Is(err, errdefs.ErrConflict) {
			t.Fatalf("expected ErrConflict for its removal, got %v", err)
		}
	})
}

func inspectNetwork(t *testing.T, networkManager orchestrator.NetworkManager, network target.Network) target.NetworkInspection {
	t.Helper()
	inspections, err := networkManager.InspectNetworks(t.Context(), []target.Network{network})
	if err != nil {
		t.Fatal(err)
	}
	if len(inspections) != 1 {
		t.Fatalf("expected one inspection of network %s, got %d", network.Name, len(inspections))
	}
	return inspections[0]
}

// inspectNetworkWithAddresses waits for the addresses of a new network: Swarm answers the
// creation before it gives them.
func inspectNetworkWithAddresses(t *testing.T, networkManager orchestrator.NetworkManager, network target.Network) target.NetworkInspection {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		inspection := inspectNetwork(t, networkManager, network)
		if len(inspection.Network.IPAM.Pools) > 0 || time.Now().After(deadline) {
			return inspection
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func checkNetworkList(t *testing.T, networkManager orchestrator.NetworkManager, expectedNetworks []target.NetworkSummary) {
	t.Helper()
	networks, err := networkManager.ListNetworks(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(networks, expectedNetworks) {
		t.Fatalf("expected the networks %+v, got %+v", expectedNetworks, networks)
	}
}
