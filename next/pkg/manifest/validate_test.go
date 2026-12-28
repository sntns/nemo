package manifest_test

import (
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/manifest"
)

// Each case replaces a part of shopManifest, or adds an installation to it.
func TestValidate(t *testing.T) {
	tests := []struct {
		name         string
		replaced     string
		replacement  string
		installation string
		expected     string
	}{
		{
			name:        "stack name with an uppercase letter",
			replaced:    "name: shop",
			replacement: "name: Shop",
			expected:    "stack name Shop",
		},
		{
			name:        "stack name that is a path",
			replaced:    "name: shop",
			replacement: "name: ../shop",
			expected:    "stack name ../shop",
		},
		{
			name:        "host and docker context",
			replaced:    "  orchestrator: swarm\n",
			replacement: "  orchestrator: swarm\n  host: tcp://vm1:2376\n  context: production\n",
			expected:    "cannot be used together",
		},
		{
			name:        "network of another stack",
			replaced:    "    external: true\n    name: edge-of-the-host\n",
			replacement: "    shared: true\n",
			expected:    "networks.edge.shared: unknown key",
		},
		{
			name:        "volume of another stack",
			replaced:    "networks:\n",
			replacement: "volumes: {uploads: {shared: true}}\nnetworks:\n",
			expected:    "volumes.uploads.shared: unknown key",
		},
		{
			name:        "external network with a setting of a network that nemo creates",
			replaced:    "    external: true\n",
			replacement: "    external: true\n    ipam: {config: [{subnet: 10.86.0.0/16}]}\n",
			expected:    "networks.edge: nemo does not create an external network, so only name is accepted with external",
		},
		{
			name:        "external volume with labels",
			replaced:    "networks:\n",
			replacement: "volumes: {uploads: {external: true, labels: {backup: daily}}}\nnetworks:\n",
			expected:    "volumes.uploads: nemo does not create an external volume, so only name is accepted with external",
		},
		{
			name:        "settings of another driver",
			replaced:    "installations:\n",
			replacement: "installer:\n  driver: docker\n  kubernetes:\n    namespace: nemo\ninstallations:\n",
			expected:    "installer.kubernetes",
		},
		{
			name:        "settings of the default driver for another one",
			replaced:    "installations:\n",
			replacement: "installer:\n  docker:\n    deadline: 1h\n  driver: kubernetes\ninstallations:\n",
			expected:    "installer.docker",
		},
		{
			name:        "deadline that is not a duration",
			replaced:    "installations:\n",
			replacement: "installer:\n  deadline: an hour\ninstallations:\n",
			expected:    "deadline: expected a duration such as 30m or 1h",
		},
		{
			name:        "negative deadline",
			replaced:    "installations:\n",
			replacement: "installer:\n  deadline: -1h\ninstallations:\n",
			expected:    "installer.deadline: -1h0m0s",
		},
		{
			name:        "credential given twice",
			replaced:    "installations:\n",
			replacement: "  - {name: registry-token, source: {env: OTHER}}\ninstallations:\n",
			expected:    "given twice",
		},
		{
			name:        "remote that is not a template",
			replaced:    "{{.Component}}:{{.Version}}",
			replacement: "{{.Component",
			expected:    "remote: template: remote:1: unclosed action",
		},
		{
			name:        "remote with an unknown variable",
			replaced:    "{{.Version}}",
			replacement: "{{.Tag}}",
			expected:    "unknown variable {{.Tag}}: use {{.Component}} and {{.Version}}",
		},
		{
			name:        "bundles without an address",
			replaced:    "remote: docker://registry.example.com/shop/{{.Component}}:{{.Version}}\n",
			replacement: "",
			expected:    "required to find the bundles of database, api",
		},
		{
			name:         "installation listed twice",
			installation: "{name: database, bundle: {version: 1.0.0}}",
			expected:     "database: this installation is listed twice",
		},
		{
			name:         "dependency that is not listed",
			installation: "{name: web, bundle: {version: 1.0.0}, dependencies: {api: frontend}}",
			expected:     "frontend",
		},
		{
			name:         "bundle in two places",
			installation: "{name: web, bundle: {file: web.json, repository: registry.example.com/shop/web}}",
			expected:     "cannot be used together",
		},
		{
			name:         "bundle without a version",
			installation: "{name: web, bundle: {repository: registry.example.com/shop/web}}",
			expected:     "version is required",
		},
		{
			name:         "bundle with an invalid address",
			installation: "{name: web, bundle: {repository: registry.example.com/Shop/web, version: 1.0.0}}",
			expected:     "registry.example.com/Shop/web",
		},
		{
			name:         "external installation with an invalid address",
			installation: "{name: cache, external: {repository: vendor.example.com/Cache}}",
			expected:     "external.repository: vendor.example.com/Cache: invalid reference format",
		},
		{
			name:         "external installation with a bundle",
			installation: "{name: cache, bundle: {version: 7.2.0}, external: {}}",
			expected:     "cache: external",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			text := shopManifest
			if tc.replaced != "" {
				text = strings.Replace(text, tc.replaced, tc.replacement, 1)
			}
			if tc.installation != "" {
				text += "  - " + tc.installation + "\n"
			}
			if text == shopManifest {
				t.Fatal("expected the test case to change the manifest")
			}

			_, err := decodeAndValidate(text)

			if !errors.Is(err, errdefs.ErrInvalid) {
				t.Fatalf("expected ErrInvalid, got %v", err)
			}
			if strings.Count(err.Error(), tc.expected) != 1 {
				t.Errorf("expected %q once in the error, got %v", tc.expected, err)
			}
		})
	}
}

// The order is that of the manifest: the stack, then its installations.
func TestValidateReportsEveryMistakeInOrder(t *testing.T) {
	stackManifest := manifest.Manifest{
		Target: manifest.Target{
			Host:    "tcp://h",
			Context: "production",
			TLS:     &manifest.TLS{CA: &manifest.Source{}},
			Images:  "cache",
		},
		History:     -1,
		Records:     "state",
		Installer:   manifest.Installer{Deadline: -1},
		Parameters:  map[string]manifest.Value{"level": {Source: &manifest.Source{}}},
		Credentials: []manifest.Credential{{Source: manifest.Source{Key: "env", Value: "TOKEN"}}},
		Installations: []manifest.Installation{
			{
				Name:         "web",
				Bundle:       manifest.BundleRef{Version: "1.0.0"},
				Parameters:   map[string]manifest.Value{"level": {Source: &manifest.Source{}}},
				Dependencies: map[string]string{"db": "database"},
			},
			{
				Name:      "api",
				Bundle:    manifest.BundleRef{File: "api.json", Version: "1.0.0"},
				Sensitive: []string{""},
			},
			{
				Name:     "legacy",
				External: &manifest.External{Outputs: map[string]manifest.Source{"url": {}}},
			},
		},
	}
	expected := `the name of the stack is required
target: host and context cannot be used together
target.images: expected registry or load
history: expected a number of runs, 0 or more
records: state is not a valid location: for a folder, write ./state
installer.deadline: -1ns is not valid: expected a duration such as 30m or 1h
target.tls.ca: expected a source: env, path, command or value
parameters.level: expected a source: env, path, command or value
web: parameters.level: expected a source: env, path, command or value
legacy: external.outputs.url: expected a source: env, path, command or value
credentials[0]: name is required
api: bundle: file and version cannot be used together, because the file has its own version
api: sensitive: the name of a parameter is empty
remote: required to find the bundles of web: set docker://REGISTRY/{{ .Component }}:{{ .Version }} or oci:DIRECTORY/{{ .Component }}.oci
web: dependency db is bound to database, which is not an installation of the stack`

	err := stackManifest.Validate()

	if err == nil || err.Error() != expected {
		t.Errorf("expected\n%s\ngot\n%v", expected, err)
	}
}

func TestValidateRecords(t *testing.T) {
	tests := []string{
		"./records",
		"../records",
		".",
		"..",
		formatSystemPath(t, "/var/lib/records"),
		"s3://bucket/prefix",
	}
	for _, records := range tests {
		t.Run(records, func(t *testing.T) {
			_, err := decodeAndValidate("schemaVersion: 1\nname: shop\nrecords: " + records + "\ninstallations: []\n")
			if err != nil {
				t.Errorf("expected a valid manifest, got %v", err)
			}
		})
	}
}

// A program that makes a manifest gets the error of a person who writes one.
func TestValidateEmptyTLS(t *testing.T) {
	stackManifest := manifest.Manifest{
		Name: "shop",
		Target: manifest.Target{
			Orchestrator: "swarm",
			Host:         "tcp://h",
			TLS:          &manifest.TLS{},
		},
	}

	err := stackManifest.Validate()

	if err == nil || err.Error() != "target.tls: set ca, or cert and key, or remove tls" {
		t.Errorf("expected the error of an empty tls, got %v", err)
	}
}

// The race detector fails this test if Validate writes to the manifest.
func TestValidateConcurrently(t *testing.T) {
	stackManifest, err := manifest.Decode([]byte(shopManifest), "/srv")
	if err != nil {
		t.Fatal(err)
	}
	var waitGroup sync.WaitGroup
	for range 2 {
		waitGroup.Go(func() {
			if err := stackManifest.Validate(); err != nil {
				t.Error(err)
			}
		})
	}
	waitGroup.Wait()
}

func TestHasSettings(t *testing.T) {
	networks := []manifest.Network{
		{Driver: "bridge"},
		{Options: map[string]string{"mtu": "1400"}},
		{Internal: new(false)},
		{Attachable: new(false)},
		{EnableIPv4: new(false)},
		{EnableIPv6: new(false)},
		{IPAM: &manifest.IPAM{}},
		{Labels: map[string]string{"team": "shop"}},
	}
	for _, network := range networks {
		if !network.HasSettings() {
			t.Errorf("expected settings in %+v", network)
		}
	}
	if (manifest.Network{Name: "edge", External: new(true)}).HasSettings() {
		t.Error("expected no setting in a network with its name and external alone")
	}

	volumes := []manifest.Volume{
		{Driver: "local"},
		{Options: map[string]string{"size": "1g"}},
		{Labels: map[string]string{"backup": "daily"}},
	}
	for _, volume := range volumes {
		if !volume.HasSettings() {
			t.Errorf("expected settings in %+v", volume)
		}
	}
	if (manifest.Volume{Name: "files", External: new(true)}).HasSettings() {
		t.Error("expected no setting in a volume with its name and external alone")
	}
}
