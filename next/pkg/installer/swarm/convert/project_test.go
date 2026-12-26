package convert_test

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/compose-spec/compose-go/v2/loader"
	"github.com/compose-spec/compose-go/v2/types"
	"github.com/moby/moby/api/types/swarm"
	"github.com/moby/moby/api/types/volume"

	"github.com/sntns/nemo/next/pkg/docker"
	"github.com/sntns/nemo/next/pkg/installer/swarm/convert"
	"github.com/sntns/nemo/next/pkg/labels"
)

// testdata/converted.json is what gill created from testdata/compose.yaml before
// this package was rewritten. If it changes, installed services restart.
func TestConvertProject(t *testing.T) {
	project := loadProject(t)
	namespace := convert.NewNamespace(project.Name)
	installationLabels := map[string]string{"io.nemo.stack": "shop"}
	configNames := map[string]string{"settings": "shop_settings-1"}
	secretNames := map[string]string{"token": "shop_token-1"}
	converted := struct {
		Services map[string]*swarm.ServiceSpec
		Networks map[string]docker.NetworkSpec
		Volumes  map[string]*volume.Volume
	}{
		Services: map[string]*swarm.ServiceSpec{},
		Networks: map[string]docker.NetworkSpec{},
		Volumes:  map[string]*volume.Volume{},
	}
	for serviceName, service := range project.Services {
		serviceSpec, err := convert.Service(namespace, project, service, configNames, secretNames, installationLabels)
		if err != nil {
			t.Fatal(err)
		}
		serviceSpec.Labels[labels.Hash], err = convert.HashService(serviceSpec)
		if err != nil {
			t.Fatal(err)
		}
		converted.Services[serviceName] = serviceSpec
	}
	for networkKey, networkConfig := range project.Networks {
		networkSpec, err := convert.Network(networkConfig, installationLabels)
		if err != nil {
			t.Fatal(err)
		}
		converted.Networks[networkKey] = networkSpec
	}
	for volumeKey, volumeConfig := range project.Volumes {
		converted.Volumes[volumeKey] = convert.Volume(volumeConfig, installationLabels)
	}

	convertedJSON, err := json.MarshalIndent(converted, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	expectedJSON, err := os.ReadFile("testdata/converted.json")
	if err != nil {
		t.Fatal(err)
	}
	if string(convertedJSON)+"\n" != string(expectedJSON) {
		t.Errorf("expected testdata/converted.json, got %s", convertedJSON)
	}
}

func loadProject(t *testing.T) *types.Project {
	t.Helper()
	document, err := os.ReadFile("testdata/compose.yaml")
	if err != nil {
		t.Fatal(err)
	}
	project, err := loader.LoadWithContext(t.Context(), types.ConfigDetails{
		WorkingDir:  "/cnab/app",
		Environment: types.Mapping{"TOKEN": "hunter2"},
		ConfigFiles: []types.ConfigFile{
			{
				Filename: "compose.yaml",
				Content:  document,
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return project
}
