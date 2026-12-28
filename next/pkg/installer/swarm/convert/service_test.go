package convert_test

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/moby/moby/api/types/swarm"

	"github.com/sntns/nemo/next/pkg/installer/swarm/convert"
	"github.com/sntns/nemo/next/pkg/labels"
)

func convertService(project *types.Project, service types.ServiceConfig) (*swarm.ServiceSpec, error) {
	installationLabels := map[string]string{labels.Stack: "shop"}
	configNames := map[string]string{"settings": "shop_settings-1"}
	secretNames := map[string]string{"token": "shop_token-1"}
	return convert.Service(convert.NewNamespace("shop"), project, service, configNames, secretNames, installationLabels)
}

// The maps of a compose service have no order. If its lists were not sorted, it
// would restart at any time.
func TestServiceIsAlwaysTheSame(t *testing.T) {
	project := loadProject(t)
	firstJSON := ""
	for range 20 {
		serviceSpec, err := convertService(project, project.Services["api"])
		if err != nil {
			t.Fatal(err)
		}
		serviceJSON, err := json.Marshal(serviceSpec)
		if err != nil {
			t.Fatal(err)
		}
		if firstJSON == "" {
			firstJSON = string(serviceJSON)
		}
		if string(serviceJSON) != firstJSON {
			t.Fatal("the same service gives another spec")
		}
	}
}

func TestServiceLabels(t *testing.T) {
	web := types.ServiceConfig{Name: "web"}
	web.Image = "nginx"
	web.Labels = types.Labels{"container": "yes"}
	web.Deploy = &types.DeployConfig{Labels: types.Labels{"service": "yes"}}

	serviceSpec, err := convertService(&types.Project{Name: "shop"}, web)
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name         string
		labels       map[string]string
		ownLabel     string
		foreignLabel string
	}{
		{
			name:         "deploy.labels are those of the service",
			labels:       serviceSpec.Labels,
			ownLabel:     "service",
			foreignLabel: "container",
		},
		{
			name:         "labels are those of the containers",
			labels:       serviceSpec.TaskTemplate.ContainerSpec.Labels,
			ownLabel:     "container",
			foreignLabel: "service",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if tc.labels[tc.ownLabel] != "yes" {
				t.Errorf("expected the label %s, got %q", tc.ownLabel, tc.labels)
			}
			if _, ok := tc.labels[tc.foreignLabel]; ok {
				t.Errorf("expected no label %s, got %q", tc.foreignLabel, tc.labels)
			}
			if tc.labels[labels.Stack] != "shop" {
				t.Errorf("expected the stack shop, got %q", tc.labels[labels.Stack])
			}
			if tc.labels[labels.Service] != "web" {
				t.Errorf("expected the service web, got %q", tc.labels[labels.Service])
			}
		})
	}
}

// The default of Swarm is to pause an update when a task fails. It would then
// never resume. Swarm refuses an update policy for a job.
func TestServiceUpdateConfig(t *testing.T) {
	parallelism := uint64(3)
	tests := []struct {
		name                  string
		mode                  string
		updateConfig          *types.UpdateConfig
		expectedFailureAction swarm.FailureAction
		expectedParallelism   uint64
		expectedNone          bool
	}{
		{
			name:                  "none",
			expectedFailureAction: swarm.UpdateFailureActionContinue,
			expectedParallelism:   1,
		},
		{
			name:                  "an empty one",
			updateConfig:          &types.UpdateConfig{},
			expectedFailureAction: swarm.UpdateFailureActionContinue,
			expectedParallelism:   1,
		},
		{
			name:                  "that of the bundle",
			updateConfig:          &types.UpdateConfig{FailureAction: "pause", Parallelism: &parallelism},
			expectedFailureAction: swarm.UpdateFailureActionPause,
			expectedParallelism:   3,
		},
		{
			name:         "none, for a job",
			mode:         "replicated-job",
			expectedNone: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			web := types.ServiceConfig{Name: "web"}
			web.Deploy = &types.DeployConfig{
				Mode:           tc.mode,
				UpdateConfig:   tc.updateConfig,
				RollbackConfig: tc.updateConfig,
			}

			serviceSpec, err := convertService(&types.Project{}, web)
			if err != nil {
				t.Fatal(err)
			}

			updateConfigs := map[string]*swarm.UpdateConfig{
				"update":   serviceSpec.UpdateConfig,
				"rollback": serviceSpec.RollbackConfig,
			}
			for name, updateConfig := range updateConfigs {
				if tc.expectedNone {
					if updateConfig != nil {
						t.Errorf("expected no %s config, got %+v", name, updateConfig)
					}
					continue
				}
				if updateConfig == nil {
					t.Fatalf("expected a %s config, got none", name)
				}
				if updateConfig.FailureAction != tc.expectedFailureAction {
					t.Errorf("%s: expected the failure action %s, got %s", name, tc.expectedFailureAction, updateConfig.FailureAction)
				}
				if updateConfig.Parallelism != tc.expectedParallelism {
					t.Errorf("%s: expected the parallelism %d, got %d", name, tc.expectedParallelism, updateConfig.Parallelism)
				}
			}
		})
	}
}

func TestServicePublishedPort(t *testing.T) {
	tests := []struct {
		published     string
		expectedPort  uint32
		expectedError string
	}{
		{published: "8080", expectedPort: 8080},
		{published: "", expectedPort: 0},
		{published: "70000", expectedError: `published port "70000": Swarm takes a single port, from 0 to 65535, not a range`},
		{published: "-1", expectedError: `published port "-1": Swarm takes a single port, from 0 to 65535, not a range`},
		{published: "8000-8010", expectedError: `published port "8000-8010": Swarm takes a single port, from 0 to 65535, not a range`},
	}
	for _, tc := range tests {
		t.Run(tc.published, func(t *testing.T) {
			web := types.ServiceConfig{Name: "web"}
			web.Ports = []types.ServicePortConfig{{Target: 80, Published: tc.published, Protocol: "tcp"}}

			serviceSpec, err := convertService(&types.Project{}, web)

			if tc.expectedError != "" {
				if err == nil || err.Error() != tc.expectedError {
					t.Errorf("expected the error %q, got %v", tc.expectedError, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			publishedPort := serviceSpec.EndpointSpec.Ports[0].PublishedPort
			if publishedPort != tc.expectedPort {
				t.Errorf("expected the port %d, got %d", tc.expectedPort, publishedPort)
			}
		})
	}
}

func TestServiceError(t *testing.T) {
	replicas := 2
	tests := []struct {
		name          string
		change        func(service *types.ServiceConfig)
		expectedError string
	}{
		{
			name: "replicas of a global service",
			change: func(service *types.ServiceConfig) {
				service.Deploy = &types.DeployConfig{Mode: "global", Replicas: &replicas}
			},
			expectedError: "replicas cannot be set in global mode",
		},
		{
			name: "an unknown mode",
			change: func(service *types.ServiceConfig) {
				service.Deploy = &types.DeployConfig{Mode: "daemon"}
			},
			expectedError: `unknown deploy mode "daemon"`,
		},
		{
			name: "a platform without an architecture",
			change: func(service *types.ServiceConfig) {
				service.Platform = "linux"
			},
			expectedError: `platform "linux": expected os/architecture`,
		},
		{
			name: "a network that the project does not have",
			change: func(service *types.ServiceConfig) {
				service.Networks = map[string]*types.ServiceNetworkConfig{"lost": nil}
			},
			expectedError: `undefined network "lost"`,
		},
		{
			name: "a volume that the project does not have",
			change: func(service *types.ServiceConfig) {
				service.Volumes = []types.ServiceVolumeConfig{{Type: "volume", Source: "lost", Target: "/data"}}
			},
			expectedError: `volume /data: undefined volume "lost"`,
		},
		{
			name: "a bind mount without a source",
			change: func(service *types.ServiceConfig) {
				service.Volumes = []types.ServiceVolumeConfig{{Type: "bind", Target: "/data"}}
			},
			expectedError: "volume /data: a bind mount needs a source",
		},
		{
			name: "a volume type that Swarm does not have",
			change: func(service *types.ServiceConfig) {
				service.Volumes = []types.ServiceVolumeConfig{{Type: "image", Target: "/data"}}
			},
			expectedError: `volume /data: type "image" is not supported by Swarm`,
		},
		{
			name: "a config that the project does not have",
			change: func(service *types.ServiceConfig) {
				service.Configs = []types.ServiceConfigObjConfig{{Source: "lost"}}
			},
			expectedError: `undefined config "lost"`,
		},
		{
			name: "a secret that the project does not have",
			change: func(service *types.ServiceConfig) {
				service.Secrets = []types.ServiceSecretConfig{{Source: "lost"}}
			},
			expectedError: `undefined secret "lost"`,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			web := types.ServiceConfig{Name: "web"}
			tc.change(&web)

			_, err := convertService(&types.Project{}, web)
			if err == nil || err.Error() != tc.expectedError {
				t.Errorf("expected the error %q, got %v", tc.expectedError, err)
			}
		})
	}
}

// testdata/converted.json does not have these fields.
func TestServiceContainerFields(t *testing.T) {
	web := types.ServiceConfig{Name: "web"}
	web.Image = "nginx"
	web.ReadOnly = true
	web.Tty = true
	web.StdinOpen = true
	web.CapDrop = []string{"MKNOD"}
	web.Sysctls = types.Mapping{"net.core.somaxconn": "1024"}
	web.GroupAdd = []string{"100"}
	web.DNSOpts = []string{"ndots:2"}
	mode := types.FileMode(0o440)
	web.Secrets = []types.ServiceSecretConfig{{Source: "token", Target: "/etc/web/token", UID: "1000", GID: "1001", Mode: &mode}}

	serviceSpec, err := convertService(&types.Project{Name: "shop"}, web)
	if err != nil {
		t.Fatal(err)
	}

	containerSpec := serviceSpec.TaskTemplate.ContainerSpec
	if !containerSpec.ReadOnly || !containerSpec.TTY || !containerSpec.OpenStdin {
		t.Errorf("expected read_only, tty and stdin_open, got %+v", containerSpec)
	}
	if !slices.Contains(containerSpec.CapabilityDrop, "CAP_MKNOD") && !slices.Contains(containerSpec.CapabilityDrop, "MKNOD") {
		t.Errorf("expected cap_drop MKNOD, got %v", containerSpec.CapabilityDrop)
	}
	if containerSpec.Sysctls["net.core.somaxconn"] != "1024" {
		t.Errorf("expected the sysctl, got %v", containerSpec.Sysctls)
	}
	if !slices.Equal(containerSpec.Groups, []string{"100"}) {
		t.Errorf("expected group_add 100, got %v", containerSpec.Groups)
	}
	if containerSpec.DNSConfig == nil || !slices.Equal(containerSpec.DNSConfig.Options, []string{"ndots:2"}) {
		t.Errorf("expected dns_opt ndots:2, got %+v", containerSpec.DNSConfig)
	}
	if len(containerSpec.Secrets) != 1 {
		t.Fatalf("expected one secret, got %+v", containerSpec.Secrets)
	}
	expectedFile := swarm.SecretReferenceFileTarget{Name: "/etc/web/token", UID: "1000", GID: "1001", Mode: 0o440}
	if file := containerSpec.Secrets[0].File; file == nil || *file != expectedFile {
		t.Errorf("expected the file %+v, got %+v", expectedFile, file)
	}
}
