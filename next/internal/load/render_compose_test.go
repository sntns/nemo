package load_test

import (
	"cmp"
	"encoding/json"
	"errors"
	"maps"
	"net/netip"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/sntns/nemo/next/internal/load"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/manifest"
	"github.com/sntns/nemo/next/pkg/target"
)

// newComposeBundle returns a bundle that nemo built from this compose document.
func newComposeBundle(t *testing.T, document string) load.Bundle {
	t.Helper()
	bundle, err := load.DecodeBundle("docker://registry.example.com/shop/api:1.4.0", "registry.example.com/shop/api", "sha256:aa", []byte(`{"schemaVersion":"1.2.0","name":"api","version":"1.4.0",
		"invocationImages":[{"imageType":"docker","image":"gill:1"}],
		"definitions":{"text":{"type":"string","default":"blue"}},
		"parameters":{"zone":{"definition":"text","destination":{"env":"ZONE"}}},
		"custom":{"io.nemo.contract":2,"io.nemo.compose":{"schemaVersion":"1.0.0","compose":[{"config":`+document+`}]}}}`))
	if err != nil {
		t.Fatal(err)
	}
	return bundle
}

// The networks and the volumes that a bundle names are those of the stack.
func TestRender(t *testing.T) {
	defaultNetwork := target.Network{Name: "shop_default"}
	tests := []struct {
		name                    string
		document                string
		expectedNetworks        []target.Network
		expectedVolumes         []target.Volume
		expectedUnnamedNetworks []string
		expectedUnnamedVolumes  []string
		expectedError           string
	}{
		{
			name:             "nothing said of a network",
			document:         `{"services":{"api":{"image":"api:1"}}}`,
			expectedNetworks: []target.Network{defaultNetwork},
		},
		{
			name:                    "a network of its own",
			document:                `{"services":{"api":{"image":"api:1","networks":["back"]}},"networks":{"back":{"driver_opts":{"encrypted":""}}}}`,
			expectedNetworks:        []target.Network{{Name: "shop_back", Options: map[string]string{"encrypted": ""}}},
			expectedUnnamedNetworks: []string{"shop_back"},
		},
		{
			name:             "one that bundles share by its name",
			document:         `{"services":{"api":{"image":"api:1","networks":["mesh"]}},"networks":{"mesh":{"name":"mesh-${ZONE}","driver":"overlay"}}}`,
			expectedNetworks: []target.Network{{Name: "mesh-blue", Driver: "overlay"}},
		},
		{
			name:     "one made outside the stack",
			document: `{"services":{"api":{"image":"api:1","networks":["proxy"]}},"networks":{"proxy":{"external":true}}}`,
		},
		{
			name:                   "volumes",
			document:               `{"services":{"api":{"image":"api:1"}},"volumes":{"data":{},"files":{"name":"files","x-nemo-volume":{"type":"slow","options":["ro"]}}}}`,
			expectedNetworks:       []target.Network{defaultNetwork},
			expectedVolumes:        []target.Volume{{Name: "files", Driver: "nfs", Options: map[string]string{"o": "addr=nas,ro"}}},
			expectedUnnamedVolumes: []string{"shop_data"},
		},
		{
			name:             "what a service is given is not read",
			document:         `{"services":{"api":{"image":"api:1","deploy":{"replicas":"${COUNT}"},"env_file":["/etc/passwd"],"extends":{"file":"other.yaml","service":"x"}}}}`,
			expectedNetworks: []target.Network{defaultNetwork},
		},
		{
			name:          "a type that the target has not",
			document:      `{"services":{"api":{"image":"api:1"}},"volumes":{"files":{"name":"files","x-nemo-volume":{"type":"fast"}}}}`,
			expectedError: `volume files: the target has no volume type "fast"`,
		},
		{
			name:          "a type and a driver",
			document:      `{"services":{"api":{"image":"api:1"}},"volumes":{"files":{"name":"files","driver":"local","x-nemo-volume":{"type":"slow"}}}}`,
			expectedError: "volume files: a volume with a type cannot have a driver",
		},
		{
			name:     "every setting of a network",
			document: `{"services":{"api":{"image":"api:1","networks":["back"]}},"networks":{"back":{"name":"back","attachable":true,"enable_ipv4":true,"enable_ipv6":false,"labels":{"team":"shop"},"ipam":{"driver":"default","options":{"a":"b"},"config":[{"subnet":"10.86.0.0/16","ip_range":"10.86.4.0/24","gateway":"10.86.4.1","aux_addresses":{"router":"10.86.4.2"}}]}}}}`,
			expectedNetworks: []target.Network{{
				Name:       "back",
				Attachable: true,
				EnableIPv4: new(true),
				EnableIPv6: new(false),
				IPAM: target.IPAM{
					Driver:  "default",
					Options: map[string]string{"a": "b"},
					Pools: []target.IPAMPool{{
						Subnet:             netip.MustParsePrefix("10.86.0.0/16"),
						IPRange:            netip.MustParsePrefix("10.86.4.0/24"),
						Gateway:            netip.MustParseAddr("10.86.4.1"),
						AuxiliaryAddresses: map[string]netip.Addr{"router": netip.MustParseAddr("10.86.4.2")},
					}},
				},
				Labels: map[string]string{"team": "shop"},
			}},
		},
		{
			name:          "a subnet that is not one",
			document:      `{"services":{"api":{"image":"api:1","networks":["back"]}},"networks":{"back":{"name":"back","ipam":{"config":[{"subnet":"10.86.0.0"}]}}}}`,
			expectedError: `network back: ipam.config[0].subnet: "10.86.0.0" is not a subnet, such as 10.0.8.0/24`,
		},
		{
			name:             "the labels of a volume",
			document:         `{"services":{"api":{"image":"api:1"}},"volumes":{"files":{"name":"files","labels":{"backup":"daily"}}}}`,
			expectedNetworks: []target.Network{defaultNetwork},
			expectedVolumes:  []target.Volume{{Name: "files", Labels: map[string]string{"backup": "daily"}}},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			resources, err := load.ComposeRenderer{}.Render(load.RenderRequest{
				StackName: "shop",
				Bundle:    newComposeBundle(t, tc.document),
				VolumeTypes: map[string]target.VolumeType{
					"slow": {VolumeDriver: target.VolumeDriver{Driver: "nfs", Options: map[string]string{"o": `addr=nas{{AppendJoin .Options ","}}`}}},
				},
				LookupVariable: func(variable string) (string, bool) {
					return map[string]string{"ZONE": "blue"}[variable], variable != "TOKEN"
				},
			})
			if tc.expectedError != "" {
				if err == nil || !strings.Contains(err.Error(), tc.expectedError) {
					t.Fatalf("expected the error %q, got %v", tc.expectedError, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}

			var stackNetworks []string
			var stackVolumes []string
			for i, network := range resources.Networks {
				if network.Hash == "" {
					t.Errorf("expected a hash for the network %s, got none", network.Name)
				}
				resources.Networks[i].Hash = ""
				stackNetworks = append(stackNetworks, network.Name)
			}
			for i, volume := range resources.Volumes {
				if volume.Hash == "" {
					t.Errorf("expected a hash for the volume %s, got none", volume.Name)
				}
				resources.Volumes[i].Hash = ""
				stackVolumes = append(stackVolumes, volume.Name)
			}
			// In JSON, options that are empty and options that are not there are not
			// told apart by the hash either.
			networks, _ := json.Marshal(resources.Networks)
			expectedNetworks, _ := json.Marshal(tc.expectedNetworks)
			if string(networks) != string(expectedNetworks) {
				t.Errorf("expected the networks %s, got %s", expectedNetworks, networks)
			}
			volumes, _ := json.Marshal(resources.Volumes)
			expectedVolumes, _ := json.Marshal(tc.expectedVolumes)
			if string(volumes) != string(expectedVolumes) {
				t.Errorf("expected the volumes %s, got %s", expectedVolumes, volumes)
			}
			if !slices.Equal(resources.UnnamedNetworks, tc.expectedUnnamedNetworks) {
				t.Errorf("expected the networks without a name %v, got %v", tc.expectedUnnamedNetworks, resources.UnnamedNetworks)
			}
			if !slices.Equal(resources.UnnamedVolumes, tc.expectedUnnamedVolumes) {
				t.Errorf("expected the volumes without a name %v, got %v", tc.expectedUnnamedVolumes, resources.UnnamedVolumes)
			}
			if !slices.Equal(resources.InstallerSettings.StackNetworks, stackNetworks) {
				t.Errorf("expected gill to be given the networks of the stack %v, got %v", stackNetworks, resources.InstallerSettings.StackNetworks)
			}
			if !slices.Equal(resources.InstallerSettings.StackVolumes, stackVolumes) {
				t.Errorf("expected gill to be given the volumes of the stack %v, got %v", stackVolumes, resources.InstallerSettings.StackVolumes)
			}
			if !slices.Equal(resources.ServiceNames, []string{"api"}) {
				t.Errorf("expected the service api, got %v", resources.ServiceNames)
			}
		})
	}
}

// What nemo creates cannot be made of a value that is read only when the installer
// starts. What gill creates can.
func TestRenderUnresolvedVariables(t *testing.T) {
	tests := []struct {
		name              string
		document          string
		expectedVariables []string
	}{
		{
			name:              "the name of a network",
			document:          `{"services":{"api":{"image":"i","networks":["mesh"]}},"networks":{"mesh":{"name":"mesh-${TOKEN}"}}}`,
			expectedVariables: []string{"TOKEN"},
		},
		{
			name:              "the subnet of a network",
			document:          `{"services":{"api":{"image":"i","networks":["mesh"]}},"networks":{"mesh":{"name":"mesh","ipam":{"config":[{"subnet":"${TOKEN}"}]}}}}`,
			expectedVariables: []string{"TOKEN"},
		},
		{
			name:              "a label of a network",
			document:          `{"services":{"api":{"image":"i","networks":["mesh"]}},"networks":{"mesh":{"name":"mesh","labels":{"owner":"${TOKEN}"}}}}`,
			expectedVariables: []string{"TOKEN"},
		},
		{
			name:              "a label of a volume",
			document:          `{"services":{"api":{"image":"i"}},"volumes":{"data":{"name":"data","labels":{"owner":"${TOKEN}"}}}}`,
			expectedVariables: []string{"TOKEN"},
		},
		{
			name:              "an option of a volume of the stack",
			document:          `{"services":{"api":{"image":"i"}},"volumes":{"files":{"name":"files","driver_opts":{"o":"password=${TOKEN}"}}}}`,
			expectedVariables: []string{"TOKEN"},
		},
		{
			name:     "an option of a volume of the bundle",
			document: `{"services":{"api":{"image":"i"}},"volumes":{"files":{"driver_opts":{"o":"password=${TOKEN}"}}}}`,
		},
		{
			name:     "an alias and a number of replicas",
			document: `{"services":{"api":{"image":"i","networks":{"back":{"aliases":["${TOKEN}"]}},"deploy":{"replicas":"${TOKEN}"}}},"networks":{"back":{}}}`,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			resources, err := load.ComposeRenderer{}.Render(load.RenderRequest{
				StackName: "shop",
				Bundle:    newComposeBundle(t, tc.document),
				LookupVariable: func(string) (string, bool) {
					return "", false
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(resources.UnresolvedVariables, tc.expectedVariables) {
				t.Errorf("expected the variables %v, got %v", tc.expectedVariables, resources.UnresolvedVariables)
			}
		})
	}
}

func TestRenderServices(t *testing.T) {
	bundle := newComposeBundle(t, `{"services":{
		"one":{"image":"i"},
		"job":{"image":"i","deploy":{"mode":"replicated-job"}},
		"three":{"image":"i","deploy":{"replicas":3}},
		"none":{"image":"i","scale":0},
		"given":{"image":"i","deploy":{"replicas":"${COUNT}"}},
		"default":{"image":"i","deploy":{"replicas":"${OTHER:-2}"}},
		"everywhere":{"image":"i","deploy":{"mode":"global"}},
		"unknown":{"image":"i","deploy":{"replicas":"${TOKEN}"}},
		"extended":{"extends":"three"},
		"debug":{"image":"i","profiles":["debug"]}}}`)
	variables := map[string]string{"COUNT": "4"}
	// The service of a profile is not deployed.
	expectedServices := map[string]load.ServiceReplicas{
		"one":        {Replicas: 1},
		"job":        {Replicas: 1},
		"three":      {Replicas: 3},
		"none":       {Replicas: 0},
		"given":      {Replicas: 4},
		"default":    {Replicas: 2},
		"everywhere": {Replicas: 1, IsMinimum: true},
		"unknown":    {Replicas: 1, IsMinimum: true},
		"extended":   {Replicas: 3},
	}

	resources, err := load.ComposeRenderer{}.Render(load.RenderRequest{
		StackName: "shop",
		Bundle:    bundle,
		LookupVariable: func(variable string) (string, bool) {
			return variables[variable], variable != "TOKEN"
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !maps.Equal(resources.Services, expectedServices) {
		t.Errorf("expected the services %v, got %v", expectedServices, resources.Services)
	}
	if len(resources.ServiceNames) != len(expectedServices) {
		t.Errorf("expected %d names of services, got %v", len(expectedServices), resources.ServiceNames)
	}
}

// The stack shares the volumes that its manifest lists, whatever the bundles say of
// them.
func TestRenderVolumesOfManifest(t *testing.T) {
	resources, err := load.ComposeRenderer{}.Render(load.RenderRequest{
		StackName: "shop",
		Bundle: newComposeBundle(t, `{
			"services":{"api":{"image":"i"}},
			"volumes":{"data":{},"files":{"x-nemo-volume":{"type":"slow"}},"logs":{"driver":"local"},"own":{}}}`),
		Volumes: map[string]manifest.Volume{
			"data":   {},
			"files":  {Name: "the-files"},
			"logs":   {External: new(true)},
			"unused": {},
		},
		VolumeTypes: map[string]target.VolumeType{
			"slow": {VolumeDriver: target.VolumeDriver{Driver: "nfs"}},
		},
		LookupVariable: func(string) (string, bool) {
			return "", true
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(resources.Networks) != 1 || resources.Networks[0].Name != "shop_default" || resources.Networks[0].Driver != "" {
		t.Errorf("expected the default network alone, got %+v", resources.Networks)
	}
	var volumes []string
	for _, volume := range resources.Volumes {
		volumes = append(volumes, volume.Name+" "+volume.Driver)
	}
	expectedVolumes := []string{"shop_data ", "the-files nfs"}
	if !slices.Equal(volumes, expectedVolumes) {
		t.Errorf("expected the volumes, each with its driver, %q, got %q", expectedVolumes, volumes)
	}
	if len(resources.UnnamedNetworks) > 0 {
		t.Errorf("expected no network without a name, got %v", resources.UnnamedNetworks)
	}
	if !slices.Equal(resources.UnnamedVolumes, []string{"shop_own"}) {
		t.Errorf("expected the volume shop_own without a name, got %v", resources.UnnamedVolumes)
	}
}

// What the manifest does not say of a network is what the bundle says.
func TestRenderNetworksOfManifest(t *testing.T) {
	const documentWithSubnet = `{
		"services":{"api":{"image":"i","networks":["back"]}},
		"networks":{"back":{"ipam":{"driver":"default","options":{"a":"1","b":"1"},"config":[{"subnet":"10.86.0.0/16","ip_range":"10.86.4.0/24"}]}}}}`
	const document = `{
		"services":{"api":{"image":"i","networks":["back"]}},
		"networks":{"back":{"driver":"bridge","driver_opts":{"mtu":"1400"},"internal":true,"labels":{"team":"shop","tier":"back"}}}}`

	tests := map[string]struct {
		document         string
		network          manifest.Network
		expectedNetworks []target.Network
	}{
		"a gateway for the subnet of the bundle": {
			document: documentWithSubnet,
			network:  manifest.Network{IPAM: &manifest.IPAM{Config: []manifest.IPAMPool{{Subnet: "10.86.0.0/16", Gateway: "10.86.4.1"}}}},
			expectedNetworks: []target.Network{{
				Name: "shop_back",
				IPAM: target.IPAM{
					Driver:  "default",
					Options: map[string]string{"a": "1", "b": "1"},
					Pools: []target.IPAMPool{{
						Subnet:  netip.MustParsePrefix("10.86.0.0/16"),
						IPRange: netip.MustParsePrefix("10.86.4.0/24"),
						Gateway: netip.MustParseAddr("10.86.4.1"),
					}},
				},
			}},
		},
		"another subnet": {
			document: documentWithSubnet,
			network:  manifest.Network{IPAM: &manifest.IPAM{Config: []manifest.IPAMPool{{Subnet: "10.87.0.0/16"}}}},
			expectedNetworks: []target.Network{{
				Name: "shop_back",
				IPAM: target.IPAM{
					Driver:  "default",
					Options: map[string]string{"a": "1", "b": "1"},
					Pools:   []target.IPAMPool{{Subnet: netip.MustParsePrefix("10.87.0.0/16")}},
				},
			}},
		},
		"an option of ipam": {
			document: documentWithSubnet,
			network:  manifest.Network{IPAM: &manifest.IPAM{Options: map[string]string{"b": "2"}}},
			expectedNetworks: []target.Network{{
				Name: "shop_back",
				IPAM: target.IPAM{
					Driver:  "default",
					Options: map[string]string{"a": "1", "b": "2"},
					Pools: []target.IPAMPool{{
						Subnet:  netip.MustParsePrefix("10.86.0.0/16"),
						IPRange: netip.MustParsePrefix("10.86.4.0/24"),
					}},
				},
			}},
		},
		"nothing but its key": {
			network: manifest.Network{},
			expectedNetworks: []target.Network{{
				Name:     "shop_back",
				Driver:   "bridge",
				Internal: true,
				Options:  map[string]string{"mtu": "1400"},
				Labels:   map[string]string{"team": "shop", "tier": "back"},
			}},
		},
		"every setting": {
			network: manifest.Network{
				Name:       "backbone",
				Options:    map[string]string{"mtu": "9000"},
				Internal:   new(false),
				Attachable: new(true),
				EnableIPv4: new(true),
				EnableIPv6: new(true),
				IPAM: &manifest.IPAM{
					Driver:  "infoblox",
					Options: map[string]string{"view": "shop"},
					Config:  []manifest.IPAMPool{{Subnet: "10.86.0.0/16"}},
				},
				Labels: map[string]string{"tier": "front"},
			},
			expectedNetworks: []target.Network{{
				Name:       "backbone",
				Driver:     "bridge",
				Attachable: true,
				EnableIPv4: new(true),
				EnableIPv6: new(true),
				IPAM: target.IPAM{
					Driver:  "infoblox",
					Options: map[string]string{"view": "shop"},
					Pools:   []target.IPAMPool{{Subnet: netip.MustParsePrefix("10.86.0.0/16")}},
				},
				Options: map[string]string{"mtu": "9000"},
				Labels:  map[string]string{"team": "shop", "tier": "front"},
			}},
		},
		"options for the driver of the bundle": {
			network: manifest.Network{Options: map[string]string{"icc": "false"}},
			expectedNetworks: []target.Network{{
				Name:     "shop_back",
				Driver:   "bridge",
				Internal: true,
				Options:  map[string]string{"mtu": "1400", "icc": "false"},
				Labels:   map[string]string{"team": "shop", "tier": "back"},
			}},
		},
		"another driver, without the options of the former one": {
			network: manifest.Network{Driver: "macvlan"},
			expectedNetworks: []target.Network{{
				Name:     "shop_back",
				Driver:   "macvlan",
				Internal: true,
				Labels:   map[string]string{"team": "shop", "tier": "back"},
			}},
		},
		"external": {
			network:          manifest.Network{External: new(true)},
			expectedNetworks: nil,
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			resources, err := load.ComposeRenderer{}.Render(load.RenderRequest{
				StackName: "shop",
				Bundle:    newComposeBundle(t, cmp.Or(tc.document, document)),
				Networks:  map[string]manifest.Network{"back": tc.network, "unused": {}},
				LookupVariable: func(string) (string, bool) {
					return "", true
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			for i := range resources.Networks {
				if resources.Networks[i].Hash == "" {
					t.Errorf("expected a hash on %s", resources.Networks[i].Name)
				}
				resources.Networks[i].Hash = ""
			}
			if !reflect.DeepEqual(resources.Networks, tc.expectedNetworks) {
				t.Errorf("expected the networks\n%+v\ngot\n%+v", tc.expectedNetworks, resources.Networks)
			}
			if len(resources.UnnamedNetworks) > 0 {
				t.Errorf("expected a network that installations may share, got %v", resources.UnnamedNetworks)
			}
		})
	}
}

// An empty ipam says nothing: the network is not created again for it.
func TestRenderEmptyIPAM(t *testing.T) {
	renderHash := func(network manifest.Network) string {
		resources, err := load.ComposeRenderer{}.Render(load.RenderRequest{
			StackName:      "shop",
			Bundle:         newComposeBundle(t, `{"services":{"api":{"image":"i"}}}`),
			Networks:       map[string]manifest.Network{"default": network},
			LookupVariable: func(string) (string, bool) { return "", true },
		})
		if err != nil {
			t.Fatal(err)
		}
		return resources.Networks[0].Hash
	}

	expectedHash := renderHash(manifest.Network{})
	for _, ipam := range []manifest.IPAM{{}, {Options: map[string]string{}}} {
		if hash := renderHash(manifest.Network{IPAM: &ipam}); hash != expectedHash {
			t.Errorf("expected the hash %s for %+v, got %s", expectedHash, ipam, hash)
		}
	}
}

// Docker refuses these addresses, but only once the services are stopped.
func TestRenderInvalidAddresses(t *testing.T) {
	tests := []struct {
		pool          manifest.IPAMPool
		expectedError string
	}{
		{pool: manifest.IPAMPool{Subnet: "10.86.0.5/16"}, expectedError: "subnet: 10.86.0.5/16 is the address of a host: use 10.86.0.0/16"},
		{pool: manifest.IPAMPool{Subnet: "10.86.0.0/16", IPRange: "10.86.4.7/24"}, expectedError: "ip_range: 10.86.4.7/24 is the address of a host: use 10.86.4.0/24"},
		{pool: manifest.IPAMPool{Subnet: "10.86.0.0/16", IPRange: "10.87.4.0/24"}, expectedError: "ip_range: 10.87.4.0/24 is not in the subnet 10.86.0.0/16"},
		{pool: manifest.IPAMPool{Subnet: "10.0.0.0/16", IPRange: "10.0.0.0/8"}, expectedError: "ip_range: 10.0.0.0/8 is not in the subnet 10.0.0.0/16"},
		{pool: manifest.IPAMPool{Subnet: "10.86.0.0/16", Gateway: "10.87.0.1"}, expectedError: "gateway: 10.87.0.1 is not in the subnet 10.86.0.0/16"},
		{pool: manifest.IPAMPool{Subnet: "10.86.0.0/16", AuxiliaryAddresses: map[string]string{"dns": "10.87.0.2"}}, expectedError: "aux_addresses.dns: 10.87.0.2 is not in the subnet 10.86.0.0/16"},
	}
	for _, tc := range tests {
		t.Run(tc.expectedError, func(t *testing.T) {
			_, err := load.ComposeRenderer{}.Render(load.RenderRequest{
				StackName:      "shop",
				Bundle:         newComposeBundle(t, `{"services":{"api":{"image":"i"}}}`),
				Networks:       map[string]manifest.Network{"default": {IPAM: &manifest.IPAM{Config: []manifest.IPAMPool{tc.pool}}}},
				LookupVariable: func(string) (string, bool) { return "", true },
			})
			expectedError := "network default: ipam.config[0]." + tc.expectedError
			if !errors.Is(err, errdefs.ErrInvalid) || err.Error() != expectedError {
				t.Errorf("expected the error %q, got %v", expectedError, err)
			}
		})
	}
}

// Nothing would be done of these settings, and a person would believe that they are.
func TestRenderSettingsOfExternal(t *testing.T) {
	const document = `{
		"services":{"api":{"image":"i","networks":["proxy"]}},
		"networks":{"proxy":{"external":true}},
		"volumes":{"files":{"external":true}}}`
	const expectedReason = ": the bundle declares it external, so the manifest can only give its name. For nemo to create it, add external: false to it in the manifest"

	tests := map[string]struct {
		request       load.RenderRequest
		expectedError string
	}{
		"network": {
			request:       load.RenderRequest{Networks: map[string]manifest.Network{"proxy": {Internal: new(true)}}},
			expectedError: "network proxy" + expectedReason,
		},
		"volume": {
			request:       load.RenderRequest{Volumes: map[string]manifest.Volume{"files": {Driver: "nfs"}}},
			expectedError: "volume files" + expectedReason,
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			tc.request.StackName = "shop"
			tc.request.Bundle = newComposeBundle(t, document)
			tc.request.LookupVariable = func(string) (string, bool) { return "", true }
			_, err := load.ComposeRenderer{}.Render(tc.request)
			if !errors.Is(err, errdefs.ErrInvalid) || err.Error() != tc.expectedError {
				t.Errorf("expected the error %q, got %v", tc.expectedError, err)
			}
		})
	}
}

// nemo compares the hashes alone: a setting that is not in the hash would never be
// changed on the target.
func TestRenderHashHasEverySetting(t *testing.T) {
	networks := map[string]manifest.Network{
		"nothing":     {},
		"driver":      {Driver: "macvlan"},
		"driver_opts": {Options: map[string]string{"mtu": "1400"}},
		"internal":    {Internal: new(true)},
		"attachable":  {Attachable: new(true)},
		"enable_ipv4": {EnableIPv4: new(true)},
		"enable_ipv6": {EnableIPv6: new(true)},
		"ipam":        {IPAM: &manifest.IPAM{Config: []manifest.IPAMPool{{Subnet: "10.86.0.0/16"}}}},
		"labels":      {Labels: map[string]string{"team": "shop"}},
	}
	settingsByHash := map[string]string{}
	for setting, network := range networks {
		resources, err := load.ComposeRenderer{}.Render(load.RenderRequest{
			StackName:      "shop",
			Bundle:         newComposeBundle(t, `{"services":{"api":{"image":"i"}}}`),
			Networks:       map[string]manifest.Network{"default": network},
			LookupVariable: func(string) (string, bool) { return "", true },
		})
		if err != nil {
			t.Fatal(err)
		}
		hash := resources.Networks[0].Hash
		if otherSetting, ok := settingsByHash[hash]; ok {
			t.Errorf("expected different hashes with %s and with %s", setting, otherSetting)
		}
		settingsByHash[hash] = setting
	}
}

func TestRenderVolumeSettingsOfManifest(t *testing.T) {
	const document = `{
		"services":{"api":{"image":"i"}},
		"volumes":{
			"typed":{"x-nemo-volume":{"type":"slow"}},
			"tuned":{"driver":"nfs","driver_opts":{"share":"a","ro":"1"},"labels":{"team":"shop","backup":"weekly"}}}}`
	tests := map[string]struct {
		volumes         map[string]manifest.Volume
		expectedVolumes []target.Volume
	}{
		"options and labels are added to those of the bundle": {
			volumes: map[string]manifest.Volume{"tuned": {Options: map[string]string{"share": "b"}, Labels: map[string]string{"backup": "daily"}}},
			expectedVolumes: []target.Volume{{
				Name:    "shop_tuned",
				Driver:  "nfs",
				Options: map[string]string{"share": "b", "ro": "1"},
				Labels:  map[string]string{"team": "shop", "backup": "daily"},
			}},
		},
		"a driver comes with its options": {
			volumes: map[string]manifest.Volume{"tuned": {Driver: "local"}},
			expectedVolumes: []target.Volume{{
				Name:   "shop_tuned",
				Driver: "local",
				Labels: map[string]string{"team": "shop", "backup": "weekly"},
			}},
		},
		"options replace the type": {
			volumes:         map[string]manifest.Volume{"typed": {Options: map[string]string{"size": "1g"}}},
			expectedVolumes: []target.Volume{{Name: "shop_typed", Options: map[string]string{"size": "1g"}}},
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			resources, err := load.ComposeRenderer{}.Render(load.RenderRequest{
				StackName:      "shop",
				Bundle:         newComposeBundle(t, document),
				Volumes:        tc.volumes,
				VolumeTypes:    map[string]target.VolumeType{"slow": {VolumeDriver: target.VolumeDriver{Driver: "rexray"}}},
				LookupVariable: func(string) (string, bool) { return "", true },
			})
			if err != nil {
				t.Fatal(err)
			}
			for i := range resources.Volumes {
				resources.Volumes[i].Hash = ""
			}
			if !reflect.DeepEqual(resources.Volumes, tc.expectedVolumes) {
				t.Errorf("expected the volumes\n%+v\ngot\n%+v", tc.expectedVolumes, resources.Volumes)
			}
		})
	}
}

// nemo must not remove what the manifest says is external, by the name that the bundle
// gives it.
func TestRenderHandedOverResources(t *testing.T) {
	resources, err := load.ComposeRenderer{}.Render(load.RenderRequest{
		StackName: "shop",
		Bundle: newComposeBundle(t, `{
			"services":{"api":{"image":"i","networks":["back","edge","proxy"]}},
			"networks":{"back":{},"edge":{"name":"shop_edge"},"proxy":{"external":true}},
			"volumes":{"data":{},"files":{"name":"shop_files"},"theirs":{"external":true}}}`),
		Networks:       map[string]manifest.Network{"back": {External: new(true)}, "edge": {External: new(true)}},
		Volumes:        map[string]manifest.Volume{"data": {External: new(true)}, "files": {External: new(true)}},
		LookupVariable: func(string) (string, bool) { return "", true },
	})
	if err != nil {
		t.Fatal(err)
	}
	if expectedNetworks := []string{"back", "shop_edge"}; !slices.Equal(resources.HandedOverNetworks, expectedNetworks) {
		t.Errorf("expected the networks %v, got %v", expectedNetworks, resources.HandedOverNetworks)
	}
	if expectedVolumes := []string{"data", "shop_files"}; !slices.Equal(resources.HandedOverVolumes, expectedVolumes) {
		t.Errorf("expected the volumes %v, got %v", expectedVolumes, resources.HandedOverVolumes)
	}
}
