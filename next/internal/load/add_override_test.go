package load_test

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/sntns/nemo/next/internal/load"
	"github.com/sntns/nemo/next/pkg/bundle"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/manifest"
)

// proxyBundleJSON is a bundle that takes an override, and that has two compose files.
const proxyBundleJSON = `{"schemaVersion": "1.2.0", "name": "proxy", "version": "1.4.0",
	"invocationImages": [{"imageType": "docker", "image": "gill:1"}],
	"definitions": {"text": {"type": "string"}, "secret": {"type": "string", "writeOnly": true}},
	"parameters": {
		"zone": {"definition": "text", "destination": {"env": "ZONE"}},
		"copies": {"definition": "text", "destination": {"env": "COPIES"}},
		"nemo-override": {"definition": "text", "destination": {"env": "NEMO_OVERRIDE"}}
	},
	"credentials": {
		"admin": {"env": "ADMIN_TOKEN"},
		"nemo-credentials": {"env": "NEMO_CREDENTIALS", "applyTo": ["install", "upgrade"]}
	},
	"custom": {"io.nemo.contract": 2, "io.nemo.compose": {"schemaVersion": "1.0.0", "compose": [
		{"config": {"services": {"web": {"image": "web:1", "deploy": {"replicas": "${COPIES}"}, "networks": ["back"]}, "worker": {"image": "web:1", "scale": 2}},
			"networks": {"back": {"name": "back"}}, "volumes": {"data": {}}}},
		{"config": {"services": {"web": {"labels": {"team": "site"}}}}}
	]}}}`

// singleBundleSource has one bundle, at every address.
type singleBundleSource struct {
	bundleJSON string
}

func (s singleBundleSource) Pull(_ context.Context, address, _ string) (bundle.PulledBundle, error) {
	return bundle.PulledBundle{
		Address: address,
		Digest:  "sha256:aa",
		JSON:    []byte(s.bundleJSON),
	}, nil
}

// loadOverriddenBundle loads this bundle for the installation proxy, with this
// override.
func loadOverriddenBundle(t *testing.T, bundleJSON, override string, parameters map[string]manifest.Value) (load.RenderedBundle, error) {
	t.Helper()
	loader := newLoader(singleBundleSource{bundleJSON: bundleJSON}, manifest.Installation{
		Name:       "proxy",
		Bundle:     manifest.BundleRef{Version: "1.4.0"},
		Override:   override,
		Parameters: parameters,
	})
	loader.Renderer = load.ComposeRenderer{}
	manifestBundles := loader.LoadManifestBundles(t.Context(), nil)
	return manifestBundles.Bundles["proxy"], manifestBundles.Problems.Err()
}

func TestAddOverride(t *testing.T) {
	tests := []struct {
		name                   string
		override               string
		expectedNetworks       []string
		expectedVolumes        []string
		expectedUnnamedVolumes []string
		expectedServices       map[string]load.ServiceReplicas
	}{
		{
			name:                   "an environment variable",
			override:               "services: {web: {environment: {LOG: debug}}}",
			expectedNetworks:       []string{"back", "shop_default"},
			expectedUnnamedVolumes: []string{"shop_data"},
			expectedServices: map[string]load.ServiceReplicas{
				"web":    {Replicas: 1, IsMinimum: true},
				"worker": {Replicas: 2},
			},
		},
		{
			name:                   "the replicas",
			override:               "services: {web: {deploy: {replicas: 3}}, worker: {scale: 0}}",
			expectedNetworks:       []string{"back", "shop_default"},
			expectedUnnamedVolumes: []string{"shop_data"},
			expectedServices: map[string]load.ServiceReplicas{
				"web":    {Replicas: 3},
				"worker": {},
			},
		},
		{
			name:                   "one more network, with an alias",
			override:               "services: {web: {networks: {edge: {aliases: ['api.${ZONE}']}}}}\nnetworks: {edge: {name: edge}}",
			expectedNetworks:       []string{"back", "edge", "shop_default"},
			expectedUnnamedVolumes: []string{"shop_data"},
			expectedServices: map[string]load.ServiceReplicas{
				"web":    {Replicas: 1, IsMinimum: true},
				"worker": {Replicas: 2},
			},
		},
		{
			name:                   "another network",
			override:               "services: {web: {networks: !override [edge]}}\nnetworks: {back: !reset null, edge: {name: edge}}",
			expectedNetworks:       []string{"edge", "shop_default"},
			expectedUnnamedVolumes: []string{"shop_data"},
			expectedServices: map[string]load.ServiceReplicas{
				"web":    {Replicas: 1, IsMinimum: true},
				"worker": {Replicas: 2},
			},
		},
		{
			name:             "the name of a volume, which the stack shares then",
			override:         "volumes: {data: {name: shop-data}}",
			expectedNetworks: []string{"back", "shop_default"},
			expectedVolumes:  []string{"shop-data"},
			expectedServices: map[string]load.ServiceReplicas{
				"web":    {Replicas: 1, IsMinimum: true},
				"worker": {Replicas: 2},
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			renderedBundle, err := loadOverriddenBundle(t, proxyBundleJSON, tc.override, nil)
			if err != nil {
				t.Fatal(err)
			}

			var networkNames []string
			for _, network := range renderedBundle.Networks {
				networkNames = append(networkNames, network.Name)
			}
			slices.Sort(networkNames)
			if !slices.Equal(networkNames, tc.expectedNetworks) {
				t.Errorf("expected the networks %v, got %v", tc.expectedNetworks, networkNames)
			}
			var volumeNames []string
			for _, volume := range renderedBundle.Volumes {
				volumeNames = append(volumeNames, volume.Name)
			}
			if !slices.Equal(volumeNames, tc.expectedVolumes) {
				t.Errorf("expected the volumes %v, got %v", tc.expectedVolumes, volumeNames)
			}
			if len(renderedBundle.UnnamedNetworks) > 0 {
				t.Errorf("expected no network without a name, got %v", renderedBundle.UnnamedNetworks)
			}
			if !slices.Equal(renderedBundle.UnnamedVolumes, tc.expectedUnnamedVolumes) {
				t.Errorf("expected the volumes without a name %v, got %v", tc.expectedUnnamedVolumes, renderedBundle.UnnamedVolumes)
			}
			if !maps.Equal(renderedBundle.Services, tc.expectedServices) {
				t.Errorf("expected the services %+v, got %+v", tc.expectedServices, renderedBundle.Services)
			}
		})
	}
}

// A variable that only the secrets and the configs of an override read becomes a
// credential.
func TestAddOverrideAddsCredentials(t *testing.T) {
	const override = "secrets: {key: {environment: TLS_KEY}, token: {environment: ADMIN_TOKEN}}\nconfigs: {zone: {environment: ZONE}, ca: {environment: CA}}"
	renderedBundle, err := loadOverriddenBundle(t, proxyBundleJSON, override, nil)
	if err != nil {
		t.Fatal(err)
	}

	expectedCredentials := map[string]string{"tls-key": "TLS_KEY", "ca": "CA"}
	if !maps.Equal(renderedBundle.OverrideCredentials, expectedCredentials) {
		t.Errorf("expected the credentials %v, got %v", expectedCredentials, renderedBundle.OverrideCredentials)
	}
	for credentialName := range expectedCredentials {
		credential := renderedBundle.Document.Credentials[credentialName]
		if !credential.Required || !slices.Equal(credential.ApplyTo, []string{"install", "upgrade"}) {
			t.Errorf("expected %s to be required by an install and an upgrade, got %+v", credentialName, credential)
		}
	}
	if len(renderedBundle.Document.Credentials) != 4 {
		t.Errorf("expected the two credentials of the bundle and two more, got %v", renderedBundle.Document.Credentials)
	}
	if !strings.Contains(renderedBundle.Override, "key: {environment: TLS_KEY}") {
		t.Errorf("expected the override as it is given, got %s", renderedBundle.Override)
	}
}

func TestAddOverrideRefuses(t *testing.T) {
	bundleWithTLSKey := strings.Replace(proxyBundleJSON, `"admin": {"env": "ADMIN_TOKEN"}`, `"tls-key": {"env": "KEY"}`, 1)
	bundleWithoutOverride := strings.Replace(proxyBundleJSON, "nemo-override", "other", 1)
	bundleWithoutCompose := strings.Replace(proxyBundleJSON, "io.nemo.compose", "com.example.compose", 1)
	tests := []struct {
		name          string
		bundleJSON    string
		override      string
		expectedError string
		expectedKind  error
	}{
		{
			name:          "a service that the bundle does not have",
			bundleJSON:    proxyBundleJSON,
			override:      "services: {db: {environment: {A: b}}}",
			expectedError: "proxy: override: services.db is not a service of the bundle",
			expectedKind:  errdefs.ErrInvalid,
		},
		{
			name:          "an image",
			bundleJSON:    proxyBundleJSON,
			override:      "services: {web: {image: 'web:2'}}",
			expectedError: "proxy: override: services.web.image: an override cannot change the images",
			expectedKind:  errdefs.ErrInvalid,
		},
		{
			name:          "a list",
			bundleJSON:    proxyBundleJSON,
			override:      "- web",
			expectedError: "proxy: override: not a compose document",
			expectedKind:  errdefs.ErrInvalid,
		},
		{
			name:          "a network with an address that is not one",
			bundleJSON:    proxyBundleJSON,
			override:      "networks: {back: {ipam: {config: [{gateway: nope}]}}}",
			expectedError: `proxy: network back: ipam.config[0].gateway: "nope" is not an IP address`,
			expectedKind:  errdefs.ErrInvalid,
		},
		{
			name:          "a credential name that is taken",
			bundleJSON:    bundleWithTLSKey,
			override:      "secrets: {key: {environment: TLS_KEY}}",
			expectedError: "proxy: override: variable TLS_KEY would use credential tls-key, which the bundle already uses for another variable: use variable KEY",
			expectedKind:  errdefs.ErrInvalid,
		},
		{
			name:          "a bundle that takes no override",
			bundleJSON:    bundleWithoutOverride,
			override:      "services: {}",
			expectedError: "proxy: override: not supported by bundle registry.example.com/shop/proxy:1.4.0",
			expectedKind:  errdefs.ErrInvalid,
		},
		{
			name:          "a bundle that says it takes one, and has no compose document",
			bundleJSON:    bundleWithoutCompose,
			override:      "services: {}",
			expectedError: "proxy: override: not supported by bundle registry.example.com/shop/proxy:1.4.0",
			expectedKind:  errdefs.ErrInvalid,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := loadOverriddenBundle(t, tc.bundleJSON, tc.override, nil)
			if !errors.Is(err, tc.expectedKind) || !strings.HasPrefix(err.Error(), tc.expectedError) {
				t.Errorf("expected the error %q, got %v", tc.expectedError, err)
			}
		})
	}

	t.Run("not an empty override, for a bundle that takes none", func(t *testing.T) {
		_, err := loadOverriddenBundle(t, bundleWithoutOverride, " \n", nil)
		if err != nil {
			t.Error(err)
		}
	})
}
