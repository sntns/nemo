package swarm

import (
	"maps"
	"testing"

	"github.com/compose-spec/compose-go/v2/types"

	"github.com/sntns/nemo/next/pkg/installer"
)

// Swarm restarts a service whose hash changes, or the names of its configs and
// secrets: those of what is installed must not change with the code. No exported
// function gives them without a Docker.
func TestSpecsStayTheSame(t *testing.T) {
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

	expectedConfigName := "shop_settings-d6bb42422d1728"
	if specs.configs[0].Name != expectedConfigName {
		t.Errorf("expected the config %s, got %s", expectedConfigName, specs.configs[0].Name)
	}
	expectedSecretName := "shop_token-9a688f2e3e3034"
	if specs.secrets[0].Name != expectedSecretName {
		t.Errorf("expected the secret %s, got %s", expectedSecretName, specs.secrets[0].Name)
	}
	expectedConfigLabels := map[string]string{
		"com.docker.stack.namespace": "shop",
		"io.nemo.bundle":             "nginx",
		"io.nemo.installation":       "site",
		"io.nemo.orchestrator":       "swarm",
		"io.nemo.stack":              "shop",
		"io.nemo.config":             "settings",
	}
	if !maps.Equal(specs.configs[0].Labels, expectedConfigLabels) {
		t.Errorf("expected the labels of the config %q, got %q", expectedConfigLabels, specs.configs[0].Labels)
	}
	expectedSecretLabels := map[string]string{
		"com.docker.stack.namespace": "shop",
		"io.nemo.bundle":             "nginx",
		"io.nemo.installation":       "site",
		"io.nemo.orchestrator":       "swarm",
		"io.nemo.stack":              "shop",
		"io.nemo.secret":             "token",
	}
	if !maps.Equal(specs.secrets[0].Labels, expectedSecretLabels) {
		t.Errorf("expected the labels of the secret %q, got %q", expectedSecretLabels, specs.secrets[0].Labels)
	}
	expectedServiceLabels := map[string]string{
		"com.docker.stack.namespace": "shop",
		"io.nemo.bundle":             "nginx",
		"io.nemo.installation":       "site",
		"io.nemo.orchestrator":       "swarm",
		"io.nemo.stack":              "shop",
		"io.nemo.service":            "web",
		"io.nemo.hash":               "508ec4230a57ce379b7311207761172f7aeb8a1d094e055246e96a5b040fcd5d",
	}
	if !maps.Equal(specs.services["web"].Labels, expectedServiceLabels) {
		t.Errorf("expected the labels of the service %q, got %q", expectedServiceLabels, specs.services["web"].Labels)
	}
}
