package load_test

import (
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/sntns/nemo/next/internal/load"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/manifest"
	"github.com/sntns/nemo/next/pkg/records"
	"github.com/sntns/nemo/next/pkg/target"
)

// No registry is asked for an installed bundle: it may be out of reach, or have the
// bundle no more.
func TestLoadInstalledBundles(t *testing.T) {
	registry := &fakeRegistry{err: errors.New("no route to host")}
	recordedBundle := records.BundleRef{
		Address:    "docker://ghcr.io/acme/api:1.4.0",
		Repository: apiRepository,
		Version:    "1.4.0",
		Digest:     "sha256:aa",
		Images:     map[string]string{apiImage: "mirror.example.com/api@sha256:bb"},
	}
	lostBundle := recordedBundle
	lostBundle.Digest = "sha256:cc"
	stackRecords := &records.StackRecords{
		Bundles: map[string]json.RawMessage{
			"sha256:aa": []byte(apiBundleJSON),
		},
		Installations: map[string]*records.Installation{
			"api": {Bundle: recordedBundle},
			"web": {Bundle: lostBundle},
		},
	}

	installedBundles := newLoader(registry).LoadInstalledBundles(stackRecords, []string{"api", "web"})

	if len(installedBundles.Bundles) != 1 {
		t.Errorf("expected the bundle of api alone, got %v", installedBundles.Bundles)
	}
	apiBundle := installedBundles.Bundles["api"]
	if !reflect.DeepEqual(apiBundle.ToRecord(), recordedBundle) {
		t.Errorf("expected the bundle %+v, got %+v", recordedBundle, apiBundle.ToRecord())
	}
	if apiBundle.InstallerImage() != "mirror.example.com/api@sha256:bb" {
		t.Errorf("expected the relocated installer, got %s", apiBundle.InstallerImage())
	}
	problems := installedBundles.Problems
	if len(problems) != 1 || problems[0].Subject != "web" || !errors.Is(problems[0].Kind, errdefs.ErrIntegrity) {
		t.Errorf("expected an integrity error about web, got %+v", problems)
	}
	if len(registry.pulls) > 0 {
		t.Errorf("expected no pull, got %v", registry.pulls)
	}
}

// The override is that of the last run, and not that of the manifest.
func TestLoadInstalledBundlesWithOverride(t *testing.T) {
	recordedOverride := records.Value("networks: {edge: {name: edge}}\nservices: {web: {networks: [edge]}}")
	loader := newLoader(nil, manifest.Installation{
		Name:     "proxy",
		Override: "networks: {other: {name: other}}",
	})
	loader.Renderer = load.ComposeRenderer{}
	stackRecords := &records.StackRecords{
		Bundles: map[string]json.RawMessage{
			"sha256:aa": []byte(proxyBundleJSON),
		},
		Installations: map[string]*records.Installation{
			"proxy": {
				Bundle: records.BundleRef{
					Address:    "docker://registry.example.com/shop/proxy:1.4.0",
					Repository: "registry.example.com/shop/proxy",
					Digest:     "sha256:aa",
				},
				Inputs: records.Inputs{
					Parameters: map[string]records.InputValue{
						"nemo-override": {Value: &recordedOverride},
					},
				},
			},
		},
	}

	installedBundles := loader.LoadInstalledBundles(stackRecords, []string{"proxy"})

	if len(installedBundles.Problems) > 0 {
		t.Fatal(installedBundles.Problems)
	}
	proxyBundle := installedBundles.Bundles["proxy"]
	if strings.TrimSpace(proxyBundle.Override) != string(recordedOverride) {
		t.Errorf("expected the override %q, got %q", recordedOverride, proxyBundle.Override)
	}
	hasEdgeNetwork := slices.ContainsFunc(proxyBundle.Networks, func(network target.Network) bool {
		return network.Name == "edge"
	})
	if !hasEdgeNetwork {
		t.Errorf("expected the network edge, got %v", proxyBundle.Networks)
	}
}

// The manifest changes the networks of an installed bundle too: another installation
// may share them.
func TestLoadInstalledBundlesWithNetworksOfManifest(t *testing.T) {
	loader := newLoader(nil, manifest.Installation{Name: "proxy"})
	loader.Renderer = load.ComposeRenderer{}
	loader.Manifest.Networks = map[string]manifest.Network{"default": {Name: "mesh"}}
	stackRecords := &records.StackRecords{
		Bundles: map[string]json.RawMessage{"sha256:aa": []byte(proxyBundleJSON)},
		Installations: map[string]*records.Installation{
			"proxy": {
				Bundle: records.BundleRef{
					Address:    "docker://registry.example.com/shop/proxy:1.4.0",
					Repository: "registry.example.com/shop/proxy",
					Digest:     "sha256:aa",
				},
			},
		},
	}

	installedBundles := loader.LoadInstalledBundles(stackRecords, []string{"proxy"})
	if err := installedBundles.Problems.Err(); err != nil {
		t.Fatal(err)
	}

	hasMesh := slices.ContainsFunc(installedBundles.Bundles["proxy"].Networks, func(network target.Network) bool {
		return network.Name == "mesh"
	})
	if !hasMesh {
		t.Errorf("expected the network mesh, got %+v", installedBundles.Bundles["proxy"].Networks)
	}
}
