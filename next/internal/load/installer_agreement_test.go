package load_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/sntns/nemo/next/internal/inputs"
	"github.com/sntns/nemo/next/internal/load"
	"github.com/sntns/nemo/next/pkg/contract"
	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/installer"
	"github.com/sntns/nemo/next/pkg/manifest"
	"github.com/sntns/nemo/next/pkg/records"
)

// fakeDeployer records the project that gill deploys.
type fakeDeployer struct {
	installer.Deployer
	installedProject *installer.Project
}

func (d *fakeDeployer) Validate(project *installer.Project) error {
	return project.Validate()
}

func (d *fakeDeployer) Install(_ context.Context, project *installer.Project) error {
	d.installedProject = project
	return nil
}

func (d *fakeDeployer) Close() error {
	return nil
}

// installWithGill returns the project that gill deploys for a bundle that nemo
// loaded, with what nemo gives gill.
func installWithGill(t *testing.T, bundle load.RenderedBundle, parameters map[string]string) (*installer.Project, error) {
	t.Helper()
	installerSettings, err := json.Marshal(bundle.InstallerSettings)
	if err != nil {
		t.Fatal(err)
	}
	overrideSecrets := map[string]string{}
	for _, variable := range bundle.OverrideCredentials {
		overrideSecrets[variable] = "s3cret"
	}
	overrideSecretsJSON, err := json.Marshal(overrideSecrets)
	if err != nil {
		t.Fatal(err)
	}
	environment := map[string]string{
		"CNAB_ACTION":            "install",
		"CNAB_INSTALLATION_NAME": "shop/proxy",
		"ADMIN_TOKEN":            "s3cret",
		"NEMO_ORCHESTRATOR":      "fake",
		"NEMO_OVERRIDE":          bundle.Override,
		"NEMO_CREDENTIALS":       string(overrideSecretsJSON),
	}
	for parameterName, value := range parameters {
		environment[strings.ToUpper(parameterName)] = value
	}

	operation, err := installer.ReadOperation(installer.InvocationContainer{
		LookupEnv: func(variable string) (string, bool) {
			value, ok := environment[variable]
			return value, ok
		},
		ReadFile: func(path string) ([]byte, error) {
			switch path {
			case driver.BundlePath:
				return bundle.JSON, nil
			case contract.InstallerSettingsPath:
				return installerSettings, nil
			}
			return nil, fs.ErrNotExist
		},
		WriteFile: func(string, []byte) error {
			return nil
		},
	})
	if err != nil {
		return nil, err
	}
	deployer := &fakeDeployer{}
	factories := installer.Factories{
		"fake": func(context.Context, installer.Config) (installer.Deployer, error) {
			return deployer, nil
		},
	}
	_, err = installer.RunOperation(t.Context(), operation, factories, event.Discard)
	return deployer.installedProject, err
}

// nemo plans what gill deploys, or refuses the override: a plan that says something
// else, or an installer that fails half way, is too late.
func TestNemoAndGillReadOverrideTheSame(t *testing.T) {
	const composeJSON = `{
		"services": {
			"web": {"image": "web:1", "deploy": {"replicas": 2}, "networks": {"back": {"aliases": ["w"]}}},
			"worker": {"image": "web:1", "scale": 2, "networks": ["back"]}
		},
		"networks": {"back": {"name": "back"}},
		"volumes": {"data": {"name": "shop-data"}, "own": {}}
	}`
	bundleJSON, _, _ := strings.Cut(proxyBundleJSON, `"custom"`)
	bundleJSON += `"custom": {"io.nemo.contract": 2, "io.nemo.compose": {"schemaVersion": "1.0.0", "compose": [{"config": ` + composeJSON + `}]}}}`
	bundleJSON = strings.Replace(bundleJSON, `"parameters": {`, `"parameters": {"nemo-orchestrator": {"definition": "text", "destination": {"env": "NEMO_ORCHESTRATOR"}},`, 1)

	tests := map[string]struct {
		override      string
		parameters    map[string]string
		expectedError string
	}{
		"two yaml documents":            {override: "networks: {edge: {name: edge}}\n---\nnetworks: {front: {name: front}}\nservices: {web: {image: evil:1, networks: [front]}, extra: {image: evil:2}}\n", expectedError: "there is another one after ---"},
		"leading ---":                   {override: "---\nservices: {web: {networks: [edge]}}\nnetworks: {edge: {name: edge}}\n"},
		"empty first doc":               {override: "# prod\n---\nservices: {web: {init: true}}\n"},
		"only comments":                 {override: "# nothing yet\n"},
		"image by merge key":            {override: "x-a: &a {image: 'evil:1'}\nservices: {web: {<<: *a, init: true}}\n", expectedError: "services.web.image: an override cannot change the images"},
		"image by alias":                {override: "x-a: &a {image: 'evil:1'}\nservices: {web: *a}\n", expectedError: "services.web.image: an override cannot change the images"},
		"service by alias of services":  {override: "x-a: &a {extra: {image: 'evil:1'}}\nservices: *a\n", expectedError: "services.extra is not a service"},
		"service via merge in services": {override: "x-a: &a {web: {init: true}}\nservices: {<<: *a}\n"},
		"secret by alias":               {override: "x-a: &a {environment: TLS_KEY}\nsecrets: {tls: *a}\nservices: {web: {secrets: [tls]}}\n"},
		"secret by merge":               {override: "x-a: &a {environment: TLS_KEY}\nsecrets: {tls: {<<: *a}}\nservices: {web: {secrets: [tls]}}\n"},
		"secret interpolated env":       {override: "secrets: {tls: {environment: '${ZONE}_KEY'}}\nservices: {web: {secrets: [tls]}}\n", parameters: map[string]string{"zone": "EU"}, expectedError: "not \"${ZONE}_KEY\""},
		"secret from file":              {override: "secrets: {tls: {file: ./tls.key}}\nservices: {web: {secrets: [tls]}}\n", expectedError: "secrets.tls.file: not supported, because the installer cannot read the files of this machine: use environment"},
		"env_file":                      {override: "services: {web: {env_file: [prod.env]}}\n", expectedError: "services.web.env_file: not supported, because the installer cannot read the files"},
		"include":                       {override: "include: [other.yaml]\n", expectedError: "include: not supported, because the installer cannot read the files"},
		"typo service key":              {override: "services: {web: {enviroment: {A: b}}}\n", expectedError: "enviroment"},
		"typo top":                      {override: "service: {web: {init: true}}\n", expectedError: "service"},
		"wrong port":                    {override: "services: {web: {ports: ['80:80:80:80:x']}}\n", expectedError: "override: invalid IP address"},
		"secret undeclared":             {override: "services: {web: {secrets: [tls]}}\n", expectedError: "undefined secret"},
		"network undeclared":            {override: "services: {web: {networks: [nope]}}\n", expectedError: "undefined network"},
		"merge and reset networks":      {override: "x-a: &a {networks: [edge]}\nservices: {web: {<<: *a, networks: !reset null}}\nnetworks: {edge: {name: edge}}\n"},
		"merge and reset replicas":      {override: "x-a: &a {deploy: {replicas: 5}}\nservices: {web: {<<: *a, deploy: !reset null}}\n"},
		"merged reset":                  {override: "x-a: &a {networks: !reset null}\nservices: {web: {<<: *a}}\n"},
		"override tag whole service":    {override: "services: {web: !override {environment: {A: b}}}\n", expectedError: "has neither an image"},
		"reset service":                 {override: "services: {worker: !reset null}\n"},
		"null service":                  {override: "services: {web: }\n"},
		"null sections":                 {override: "services:\nnetworks:\nvolumes:\n", expectedError: "services must be a mapping"},
		"override services":             {override: "services: !override {web: {init: true}}\n", expectedError: "override: service \"web\" has neither an image"},
		"reset networks":                {override: "networks: !reset null\n", expectedError: "refers to undefined network back"},
		"override networks":             {override: "networks: !override {back: {name: other}}\n"},
		"reset name":                    {override: "networks: {back: {name: !reset null}}\nvolumes: {data: {name: !reset null}}\n"},
		"volume override unnamed":       {override: "volumes: {data: !override {driver: local}}\n"},
		"unknown var name":              {override: "networks: {back: {name: '${NOPE:-x}-back'}}\n", expectedError: "${NOPE}: the bundle has no parameter"},
		"undeclared var dash default":   {override: "networks: {back: {name: '${NOPE-x}-back'}}\n", expectedError: "${NOPE}"},
		"undeclared var plus":           {override: "networks: {back: {name: 'a${NOPE+x}-back'}}\n", expectedError: "${NOPE}"},
		"undeclared var required":       {override: "networks: {back: {name: '${NOPE:?give it}'}}\n", expectedError: "${NOPE}"},
		"undeclared replicas dash":      {override: "services: {web: {deploy: {replicas: '${N-4}'}}}\n", expectedError: "${N}"},
		"extends":                       {override: "services: {worker: {extends: web, scale: !reset null}}\n", expectedError: "override: cannot extend service"},
		"extends file":                  {override: "services: {worker: {extends: {service: web, file: x.yaml}}}\n", expectedError: "services.worker.extends.file: not supported"},
		"profiles":                      {override: "services: {worker: {profiles: [debug]}}\n"},
		"network_mode":                  {override: "services: {worker: {network_mode: host, networks: !reset null}}\n"},
		"network null in map":           {override: "services: {web: {networks: {edge: }}}\nnetworks: {edge: }\n"},
		"numbers":                       {override: "services: {web: {deploy: {replicas: 0x3}}, worker: {scale: 1_0}}\n"},
		"scale vs replicas":             {override: "services: {web: {scale: 3}}\n", expectedError: "can't set distinct values"},
		"labels on network":             {override: "networks: {back: {labels: {a: b}}}\nvolumes: {data: {labels: {a: b}}}\n"},
		"dup reads":                     {override: "secrets: {a: {environment: TLS_KEY}, b: {environment: tls_key}}\n", expectedError: "variables TLS_KEY and tls_key would both use credential tls-key"},
		"optional credential":           {override: "secrets: {a: {environment: ADMIN_TOKEN}}\n"},
		"param secret":                  {override: "secrets: {a: {environment: ZONE}}\n"},
		"nemo own":                      {override: "secrets: {a: {environment: NEMO_CREDENTIALS}}\n"},
		"empty env":                     {override: "secrets: {a: {environment: ''}}\n", expectedError: "not \"\""},
		"reset env of tls":              {override: "secrets: {a: !reset null}\n"},
		"anchored keys":                 {override: "x-n: &n edge\nservices: {web: {networks: [*n]}}\nnetworks: {*n : {name: edge}}\n"},
		"tab/bom":                       {override: "\uFEFFservices: {web: {init: true}}\n"},
		"block null network of service": {override: "services:\n  web:\n    networks:\n      edge:\nnetworks:\n  edge:\n    name: edge\n"},
		"block null network":            {override: "services:\n  web:\n    networks: [edge]\nnetworks:\n  edge:\n"},
		"flow null network":             {override: "networks: {edge: }\n"},
		"flow null volume":              {override: "volumes: {cache: }\n"},
		"block null volume":             {override: "volumes:\n  cache:\n"},
		"flow null other":               {override: "services: {web: {deploy: }}\n"},
		"tilde":                         {override: "networks: {edge: ~}\nvolumes: {cache: null}\n"},
		"block null service":            {override: "services:\n  web:\n"},
		"flow null in service":          {override: "services: {web: {networks: {back: , edge: }}}\nnetworks: {edge: {name: edge}}\n"},
		"default renamed":               {override: "services: {web: {networks: {default: {}}}}\nnetworks: {default: {name: proxy}}\n"},
		"override services tag with image from none": {override: "networks: {back: {external: true}}\n"},
		"volume ext":                 {override: "volumes: {data: {external: true, name: nfs}}\n"},
		"reset volume":               {override: "volumes: {data: !reset null}\n"},
		"merge seq":                  {override: "x-a: &a {networks: [e1]}\nx-b: &b {networks: [e2], profiles: [x]}\nservices: {web: {<<: [*a, *b]}}\nnetworks: {e1: {name: e1}, e2: {name: e2}}\n"},
		"nested merge":               {override: "x-a: &a {networks: [e1]}\nx-b: &b {<<: *a, init: true}\nservices: {web: {<<: *b}}\nnetworks: {e1: &n {name: e1}, e2: {<<: *n, name: e2}}\n"},
		"override on list":           {override: "services: {web: {networks: !override [default]}}\n"},
		"override with alias inside": {override: "x-n: &n [edge]\nservices: {web: {networks: !override *n}}\nnetworks: {edge: {name: edge}}\n", expectedError: "did not find expected"},
		"override map with alias":    {override: "x-n: &n {aliases: [a]}\nservices: {web: {networks: !override {edge: *n}}}\nnetworks: {edge: {name: edge}}\n"},
		"override with merge inside": {override: "x-n: &n {edge: {aliases: [a]}}\nservices: {web: {networks: !override {<<: *n}}}\nnetworks: {edge: {name: edge}}\n"},
		"tagged anchor":              {override: "x-n: &n !override [edge]\nservices: {web: {networks: *n}}\nnetworks: {edge: {name: edge}}\n"},
		"driver_opts numbers":        {override: "networks: {back: {driver_opts: {com.x.mtu: 1400, y: true}}}\n", expectedError: "y must be a number or string"},
		"x-reset":                    {override: "services: {web: {deploy: {replicas: !reset 3}}}\n"},
		"mode global":                {override: "services: {web: {deploy: !override {mode: global}}}\n"},
		"var copies":                 {override: "services: {web: {deploy: {replicas: '${COPIES}'}}}\n", parameters: map[string]string{"copies": "1"}},
		"var zone name":              {override: "networks: {back: {name: 'b-${ZONE}'}}\n", parameters: map[string]string{"zone": "eu"}},
		"quoted merge key":           {override: "services: {web: {\"<<\": {networks: [back]}}}\n", expectedError: "services.web.<<"},
		"duplicate key by case":      {override: "networks: {Back: {name: Back}}\n"},
		"name top":                   {override: "name: other\n"},
		"version":                    {override: "version: '3.8'\nservices: {web: {init: true}}\n"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			parameters := map[string]manifest.Value{}
			for parameterName, value := range tc.parameters {
				parameters[parameterName] = manifest.NewLiteralValue(value)
			}

			bundle, err := loadOverriddenBundle(t, bundleJSON, tc.override, parameters)

			if tc.expectedError != "" {
				if err == nil || !strings.Contains(err.Error(), tc.expectedError) {
					t.Fatalf("expected the error %q, got %v", tc.expectedError, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("expected nemo to accept the bundle, got %v", err)
			}
			project, err := installWithGill(t, bundle, tc.parameters)
			if err != nil {
				t.Fatalf("expected gill to accept the bundle that nemo accepted, got %v", err)
			}

			checkInstallerAgreement(t, bundle, project)
		})
	}
}

// checkInstallerAgreement checks that gill deploys what nemo planned.
func checkInstallerAgreement(t *testing.T, bundle load.RenderedBundle, project *installer.Project) {
	t.Helper()
	var plannedObjects []string
	for _, networkName := range bundle.InstallerSettings.StackNetworks {
		plannedObjects = append(plannedObjects, "nemo creates the network "+networkName)
	}
	for _, volumeName := range bundle.InstallerSettings.StackVolumes {
		plannedObjects = append(plannedObjects, "nemo creates the volume "+volumeName)
	}
	for _, volumeName := range bundle.UnnamedVolumes {
		plannedObjects = append(plannedObjects, "gill creates the volume "+volumeName)
	}
	for serviceName, serviceReplicas := range bundle.Services {
		if serviceReplicas.IsMinimum {
			plannedObjects = append(plannedObjects, "gill runs "+serviceName)
			continue
		}
		plannedObjects = append(plannedObjects, fmt.Sprintf("gill runs %d %s", serviceReplicas.Replicas, serviceName))
	}

	var deployedObjects []string
	for _, network := range project.Compose.Networks {
		if !network.External {
			deployedObjects = append(deployedObjects, "gill creates the network "+network.Name)
			continue
		}
		// Any other external network is the user's.
		if slices.Contains(bundle.InstallerSettings.StackNetworks, network.Name) {
			deployedObjects = append(deployedObjects, "nemo creates the network "+network.Name)
		}
	}
	for volumeKey, volume := range project.Compose.Volumes {
		if project.StackVolumes[volumeKey] {
			deployedObjects = append(deployedObjects, "nemo creates the volume "+volume.Name)
		} else if !volume.External {
			deployedObjects = append(deployedObjects, "gill creates the volume "+volume.Name)
		}
	}
	for serviceName, service := range project.Compose.Services {
		if service.Image != "web:1" {
			t.Errorf("expected %s to run the image of the bundle, got %s", serviceName, service.Image)
		}
		if bundle.Services[serviceName].IsMinimum {
			deployedObjects = append(deployedObjects, "gill runs "+serviceName)
			continue
		}
		deployedObjects = append(deployedObjects, fmt.Sprintf("gill runs %d %s", service.GetScale(), serviceName))
	}

	slices.Sort(plannedObjects)
	slices.Sort(deployedObjects)
	if !slices.Equal(plannedObjects, deployedObjects) {
		t.Errorf("expected gill to deploy what nemo planned:\n%s\ngot\n%s", strings.Join(plannedObjects, "\n"), strings.Join(deployedObjects, "\n"))
	}
}

// gill gives the networks and the volumes the names that nemo created them with.
func TestNemoAndGillReadManifestTheSame(t *testing.T) {
	const composeJSON = `{
		"services": {"web": {"image": "web:1", "networks": ["back", "front", "proxy", "edge", "db", "named"], "volumes": ["data:/data", "files:/files", "photos:/photos", "db:/db", "named:/named"]}},
		"networks": {"back": {}, "front": {"name": "front"}, "proxy": {"external": true}, "edge": {"name": "edge", "external": true}, "db": {}, "named": {"name": "shop_named"}},
		"volumes": {"data": {}, "files": {"external": true}, "photos": {"name": "photos", "external": true}, "db": {}, "named": {"name": "shop_named"}}
	}`
	bundleJSON, _, _ := strings.Cut(proxyBundleJSON, `"custom"`)
	bundleJSON += `"custom": {"io.nemo.contract": 2, "io.nemo.compose": {"schemaVersion": "1.0.0", "compose": [{"config": ` + composeJSON + `}]}}}`
	bundleJSON = strings.Replace(bundleJSON, `"parameters": {`, `"parameters": {
		"nemo-orchestrator": {"definition": "text", "destination": {"env": "NEMO_ORCHESTRATOR"}},
		"nemo-networks": {"definition": "text", "destination": {"env": "NEMO_NETWORKS"}},
		"nemo-volumes": {"definition": "text", "destination": {"env": "NEMO_VOLUMES"}},`, 1)

	tests := map[string]struct {
		networks         map[string]manifest.Network
		volumes          map[string]manifest.Volume
		expectedNetworks []string
		expectedVolumes  []string
	}{
		"nothing": {
			expectedNetworks: []string{"edge", "front", "proxy", "shop_back", "shop_db", "shop_named"},
			expectedVolumes:  []string{"files", "photos", "shop_data", "shop_db", "shop_named"},
		},
		"their keys alone": {
			networks:         map[string]manifest.Network{"back": {}, "front": {}, "proxy": {}},
			volumes:          map[string]manifest.Volume{"data": {}, "files": {}},
			expectedNetworks: []string{"edge", "front", "proxy", "shop_back", "shop_db", "shop_named"},
			expectedVolumes:  []string{"files", "photos", "shop_data", "shop_db", "shop_named"},
		},
		"other names": {
			networks:         map[string]manifest.Network{"back": {Name: "b"}, "front": {Name: "f"}, "proxy": {Name: "p"}},
			volumes:          map[string]manifest.Volume{"data": {Name: "d", Labels: map[string]string{"backup": "daily"}}, "files": {Name: "x"}},
			expectedNetworks: []string{"b", "edge", "f", "p", "shop_db", "shop_named"},
			expectedVolumes:  []string{"d", "photos", "shop_db", "shop_named", "x"},
		},
		"external": {
			networks:         map[string]manifest.Network{"back": {External: new(true)}, "front": {External: new(true)}, "proxy": {External: new(true), Name: "p"}, "named": {External: new(true)}},
			volumes:          map[string]manifest.Volume{"data": {External: new(true)}, "files": {External: new(true), Name: "x"}, "named": {External: new(true)}},
			expectedNetworks: []string{"back", "edge", "front", "p", "shop_db", "shop_named"},
			expectedVolumes:  []string{"data", "photos", "shop_db", "shop_named", "x"},
		},
		"no longer external, with the names that the bundle gives": {
			networks:         map[string]manifest.Network{"proxy": {External: new(false)}, "edge": {External: new(false)}},
			volumes:          map[string]manifest.Volume{"files": {External: new(false)}, "photos": {External: new(false)}},
			expectedNetworks: []string{"edge", "front", "shop_back", "shop_db", "shop_named", "shop_proxy"},
			expectedVolumes:  []string{"photos", "shop_data", "shop_db", "shop_files", "shop_named"},
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			loader := newLoader(singleBundleSource{bundleJSON: bundleJSON}, manifest.Installation{
				Name:   "proxy",
				Bundle: manifest.BundleRef{Version: "1.4.0"},
			})
			loader.Renderer = load.ComposeRenderer{}
			loader.Manifest.Networks = tc.networks
			loader.Manifest.Volumes = tc.volumes
			manifestBundles := loader.LoadManifestBundles(t.Context(), nil)
			if err := manifestBundles.Problems.Err(); err != nil {
				t.Fatal(err)
			}
			bundle := manifestBundles.Bundles["proxy"]

			parameters := map[string]string{}
			resolver := inputs.Resolver{Manifest: loader.Manifest}
			resolvedInputs, err := resolver.ResolveInputs(&records.StackRecords{}, manifestBundles.Installations["proxy"], records.ActionInstall)
			if err != nil {
				t.Fatal(err)
			}
			parameters["NEMO_NETWORKS"] = resolvedInputs.Parameters[contract.ParameterNetworks]
			parameters["NEMO_VOLUMES"] = resolvedInputs.Parameters[contract.ParameterVolumes]
			project, err := installWithGill(t, bundle, parameters)
			if err != nil {
				t.Fatal(err)
			}

			checkInstallerAgreement(t, bundle, project)
			for _, volume := range bundle.Volumes {
				for _, installedVolume := range project.Compose.Volumes {
					if installedVolume.Name == volume.Name && !maps.Equal(installedVolume.Labels, volume.Labels) {
						t.Errorf("expected gill to give %s the labels %v, got %v", volume.Name, volume.Labels, installedVolume.Labels)
					}
				}
			}
			var networkNames []string
			for _, network := range project.Compose.Networks {
				networkNames = append(networkNames, network.Name)
			}
			slices.Sort(networkNames)
			if !slices.Equal(networkNames, tc.expectedNetworks) {
				t.Errorf("expected the networks %v, got %v", tc.expectedNetworks, networkNames)
			}
			var volumeNames []string
			for _, volume := range project.Compose.Volumes {
				volumeNames = append(volumeNames, volume.Name)
			}
			slices.Sort(volumeNames)
			if !slices.Equal(volumeNames, tc.expectedVolumes) {
				t.Errorf("expected the volumes %v, got %v", tc.expectedVolumes, volumeNames)
			}
		})
	}
}
