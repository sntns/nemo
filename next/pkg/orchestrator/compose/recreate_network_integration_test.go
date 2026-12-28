//go:build integration

package compose_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/moby/moby/api/types/network"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/orchestrator/orchestratortest"
	"github.com/sntns/nemo/next/pkg/target"
)

// The containers go on, with their ports, their aliases and their other networks.
// One that is stopped is moved too: Docker does not start it on a network that was
// made again.
func TestRecreateNetworkUnderContainers(t *testing.T) {
	env := newDockerEnv(t)
	shop := env.openStack("shop")
	frontNetwork := target.Network{Name: "shop_front", Hash: "sha256:1"}
	backNetwork := target.Network{Name: "shop_back", Hash: "sha256:2"}
	for _, declaredNetwork := range []target.Network{frontNetwork, backNetwork} {
		if err := shop.CreateNetwork(t.Context(), declaredNetwork); err != nil {
			t.Fatal(err)
		}
	}

	httpPort := network.MustParsePort("80/tcp")
	webOptions := newContainerOptions("shop_front", target.Attachment{Stack: "shop", Installation: "web", Service: "web"})
	webOptions.Config.Cmd = []string{"httpd", "-f", "-p", "80", "-h", "/etc"}
	webOptions.Config.ExposedPorts = network.PortSet{httpPort: {}}
	webOptions.HostConfig.PortBindings = network.PortMap{httpPort: {{HostPort: testDaemon.Ports[0]}}}
	webID := env.runContainer(webOptions)

	proxyOptions := newContainerOptions("shop_front", target.Attachment{Stack: "shop", Installation: "proxy", Service: "proxy"})
	proxyOptions.NetworkingConfig.EndpointsConfig["shop_back"] = &network.EndpointSettings{
		Aliases: []string{"proxy.back"},
	}
	proxyID := env.runContainer(proxyOptions)

	migrateOptions := newContainerOptions("shop_front", target.Attachment{Stack: "shop", Installation: "api", Service: "migrate"})
	migrateOptions.Config.Cmd = []string{"true"}
	migrateID := env.runContainerToEnd(migrateOptions)

	webStart := env.inspectContainer(webID).State.StartedAt
	proxyStart := env.inspectContainer(proxyID).State.StartedAt
	stopMeasure := orchestratortest.MeasureDowntime(t, "http://127.0.0.1:"+testDaemon.Ports[0]+"/passwd")

	frontNetwork.Hash = "sha256:3"
	frontNetwork.Options = map[string]string{"com.docker.network.driver.mtu": "1400"}
	recreateStart := time.Now()
	if err := shop.RecreateNetwork(t.Context(), frontNetwork); err != nil {
		t.Fatal(err)
	}
	recreateDuration := time.Since(recreateStart)
	t.Logf("made again in %s; the longest time without an answer of its port is %s", recreateDuration.Round(time.Millisecond), stopMeasure().Round(time.Millisecond))

	inspection := env.inspectNetwork(shop, frontNetwork)
	if inspection.Network.Hash != frontNetwork.Hash {
		t.Errorf("expected the network to have the hash %s, got %+v", frontNetwork.Hash, inspection.Network)
	}
	if inspection.Network.Options["com.docker.network.driver.mtu"] != "1400" {
		t.Errorf("expected the network to have its new option, got %+v", inspection.Network)
	}
	if len(inspection.Attachments) != 3 {
		t.Errorf("expected web, proxy and migrate on the network, got %+v", inspection.Attachments)
	}

	web := env.inspectContainer(webID)
	if web.State.StartedAt != webStart {
		t.Errorf("expected web to go on since %s, got a start at %s", webStart, web.State.StartedAt)
	}
	proxy := env.inspectContainer(proxyID)
	if proxy.State.StartedAt != proxyStart {
		t.Errorf("expected proxy to go on since %s, got a start at %s", proxyStart, proxy.State.StartedAt)
	}
	proxyNetworks := proxy.NetworkSettings.Networks
	if len(proxyNetworks) != 2 {
		t.Fatalf("expected proxy on both networks, got %+v", proxyNetworks)
	}
	if !slices.Equal(proxyNetworks["shop_front"].Aliases, []string{"proxy"}) {
		t.Errorf("expected the alias proxy on shop_front, got %+v", proxyNetworks["shop_front"])
	}
	if !slices.Equal(proxyNetworks["shop_back"].Aliases, []string{"proxy.back"}) {
		t.Errorf("expected the alias proxy.back on shop_back, got %+v", proxyNetworks["shop_back"])
	}

	env.startContainer(migrateID)
	env.waitForExit(migrateID)
	migrate := env.inspectContainer(migrateID)
	if migrate.State.ExitCode != 0 || migrate.State.Error != "" {
		t.Errorf("expected the stopped container to run again, got %+v", migrate.State)
	}
}

// Docker would remove the network under a stopped container, which would not start
// again.
func TestRecreateNetworkUnderStoppedContainer(t *testing.T) {
	env := newDockerEnv(t)
	shop := env.openStack("shop")
	declaredNetwork := target.Network{Name: "shop_default", Hash: "sha256:1"}
	if err := shop.CreateNetwork(t.Context(), declaredNetwork); err != nil {
		t.Fatal(err)
	}
	debugID := env.runContainer(newContainerOptions("shop_default", target.Attachment{Service: "debug"}))
	env.killContainer(debugID)
	formerInspection := env.inspectNetwork(shop, declaredNetwork)
	if !slices.Equal(formerInspection.Attachments, []target.Attachment{{Service: "shop-by-hand-debug-1"}}) {
		t.Fatalf("expected the stopped container on the network, got %+v", formerInspection.Attachments)
	}

	err := shop.RecreateNetwork(t.Context(), target.Network{Name: "shop_default", Hash: "sha256:2"})
	if !errors.Is(err, errdefs.ErrConflict) {
		t.Fatalf("expected a conflict, got %v", err)
	}
	if !strings.Contains(err.Error(), "shop-by-hand-debug-1") {
		t.Fatalf("expected the error to name the container, got %v", err)
	}

	inspection := env.inspectNetwork(shop, declaredNetwork)
	if inspection.ID != formerInspection.ID {
		t.Fatalf("expected the network %s to stay, got %s", formerInspection.ID, inspection.ID)
	}
	env.startContainer(debugID)
}
