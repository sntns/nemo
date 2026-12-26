package load_test

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/sntns/nemo/next/internal/load"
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
			name:          "a network that nemo cannot make",
			document:      `{"services":{"api":{"image":"api:1","networks":["back"]}},"networks":{"back":{"attachable":true}}}`,
			expectedError: "network back: attachable is not supported yet for a network of the stack",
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

			var stackObjects []string
			for i, network := range resources.Networks {
				if network.Hash == "" {
					t.Errorf("expected a hash for the network %s, got none", network.Name)
				}
				resources.Networks[i].Hash = ""
				stackObjects = append(stackObjects, network.Name)
			}
			for i, volume := range resources.Volumes {
				if volume.Hash == "" {
					t.Errorf("expected a hash for the volume %s, got none", volume.Name)
				}
				resources.Volumes[i].Hash = ""
				stackObjects = append(stackObjects, volume.Name)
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
			if !slices.Equal(resources.InstallerSettings.StackObjects, stackObjects) {
				t.Errorf("expected gill to be given the objects of the stack %v, got %v", stackObjects, resources.InstallerSettings.StackObjects)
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
			"logs":   {External: true},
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
