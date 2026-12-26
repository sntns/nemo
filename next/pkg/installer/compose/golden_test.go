package compose

import (
	"maps"
	"testing"

	"github.com/compose-spec/compose-go/v2/types"

	"github.com/sntns/nemo/next/pkg/installer"
)

// A container whose hash changes is made again: the hash of what is installed must
// not change with the code. No exported function gives it without a Docker.
func TestHashService(t *testing.T) {
	web := types.ServiceConfig{Name: "web"}
	web.Image = "nginx:1"
	web.Networks = map[string]*types.ServiceNetworkConfig{"back": nil}
	web.Configs = []types.ServiceConfigObjConfig{{Source: "settings", Target: "/etc/settings"}}
	web.Secrets = []types.ServiceSecretConfig{{Source: "token"}}
	project := &installer.Project{
		Installation: installer.Installation{Stack: "shop", Name: "site", Bundle: "nginx"},
		Compose: &types.Project{
			Name:     "shop",
			Services: types.Services{"web": web},
			Networks: types.Networks{"back": {Name: "shop_back"}},
			Configs:  types.Configs{"settings": {Name: "shop_settings", Content: "level: info"}},
			Secrets:  types.Secrets{"token": {Name: "shop_token", Content: "hunter2"}},
		},
	}

	specs, err := newInstallationSpecs(project)
	if err != nil {
		t.Fatal(err)
	}

	serviceSpec := specs.services["web"]
	expectedHash := "cdab64a6774ba0a2fca53e45dc585e6fb1c6a225d558953aaa1c39fa910dbaa8.664aed9ba9cf42186999c79139f06d8af6af3a58ad1a5fca51f5d54ebf83beef"
	if serviceSpec.Hash != expectedHash {
		t.Errorf("expected the hash %s, got %s", expectedHash, serviceSpec.Hash)
	}
	expectedLabels := map[string]string{
		"com.docker.compose.oneoff":  "False",
		"com.docker.compose.project": "shop",
		"com.docker.compose.service": "web",
		"io.nemo.bundle":             "nginx",
		"io.nemo.installation":       "site",
		"io.nemo.orchestrator":       "compose",
		"io.nemo.service":            "web",
		"io.nemo.stack":              "shop",
	}
	if !maps.Equal(serviceSpec.Config.Labels, expectedLabels) {
		t.Errorf("expected the labels %q, got %q", expectedLabels, serviceSpec.Config.Labels)
	}
}
