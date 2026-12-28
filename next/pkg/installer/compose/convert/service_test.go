package convert_test

import (
	"encoding/json"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"

	"github.com/sntns/nemo/next/pkg/installer/compose/convert"
)

// The maps of a compose service have no order. If its lists were not sorted, its
// containers would restart at any time.
func TestServiceIsAlwaysTheSame(t *testing.T) {
	project := loadProject(t)
	firstSpec := convertServiceToJSON(t, project, project.Services["api"])
	for range 20 {
		if convertServiceToJSON(t, project, project.Services["api"]) != firstSpec {
			t.Fatal("the same service gives another spec")
		}
	}

	changedService := project.Services["api"]
	changedService.Image = "registry.example/api:1.3"
	if convertServiceToJSON(t, project, changedService) == firstSpec {
		t.Error("a new image gives the same spec")
	}
}

func convertServiceToJSON(t *testing.T, project *types.Project, service types.ServiceConfig) string {
	t.Helper()
	serviceSpec, err := convert.Service(project, service, nil)
	if err != nil {
		t.Fatal(err)
	}
	serviceJSON, err := json.Marshal(serviceSpec)
	if err != nil {
		t.Fatal(err)
	}
	return string(serviceJSON)
}

func TestServiceError(t *testing.T) {
	tests := []struct {
		name          string
		change        func(service *types.ServiceConfig)
		expectedError string
	}{
		{
			name: "a DNS server that is a name",
			change: func(service *types.ServiceConfig) {
				service.DNS = types.StringList{"resolver"}
			},
			expectedError: `dns: ParseAddr("resolver"): unable to parse IP`,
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
			name: "an address that is a name",
			change: func(service *types.ServiceConfig) {
				service.Networks = map[string]*types.ServiceNetworkConfig{"back": {Ipv4Address: "api"}}
			},
			expectedError: `networks.back.ipv4_address: ParseAddr("api"): unable to parse IP`,
		},
		{
			name: "a volume that the project does not have",
			change: func(service *types.ServiceConfig) {
				service.Volumes = []types.ServiceVolumeConfig{{Type: "volume", Source: "lost", Target: "/data"}}
			},
			expectedError: `volume /data: undefined volume "lost"`,
		},
		{
			name: "a volume that only Swarm has",
			change: func(service *types.ServiceConfig) {
				service.Volumes = []types.ServiceVolumeConfig{{Type: "cluster", Target: "/data"}}
			},
			expectedError: `volume /data: type "cluster" is not supported by Compose`,
		},
		{
			name: "a config that the project does not have",
			change: func(service *types.ServiceConfig) {
				service.Configs = []types.ServiceConfigObjConfig{{Source: "lost"}}
			},
			expectedError: `undefined config "lost"`,
		},
		{
			name: "a secret whose owner is a name",
			change: func(service *types.ServiceConfig) {
				service.Secrets = []types.ServiceSecretConfig{{Source: "token", UID: "root"}}
			},
			expectedError: `secret token uid: strconv.Atoi: parsing "root": invalid syntax`,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			project := loadProject(t)
			service := project.Services["proxy"]
			tc.change(&service)

			_, err := convert.Service(project, service, nil)
			if err == nil || err.Error() != tc.expectedError {
				t.Errorf("expected the error %q, got %v", tc.expectedError, err)
			}
		})
	}
}

func newService(change func(serviceConfig *types.ServiceConfig)) types.ServiceConfig {
	serviceConfig := types.ServiceConfig{Name: "api"}
	serviceConfig.Image = "registry.example/api:1.2"
	change(&serviceConfig)
	return serviceConfig
}

// A namespace of a service is that of its first container.
func TestServiceNamespaces(t *testing.T) {
	serviceConfig := newService(func(serviceConfig *types.ServiceConfig) {
		serviceConfig.NetworkMode = "service:proxy"
		serviceConfig.Ipc = "service:proxy"
		serviceConfig.Pid = "service:proxy"
	})

	serviceSpec, err := convert.Service(&types.Project{Name: "shop"}, serviceConfig, nil)
	if err != nil {
		t.Fatal(err)
	}

	if serviceSpec.Host.NetworkMode != "container:shop-proxy-1" {
		t.Errorf("expected the network of shop-proxy-1, got %s", serviceSpec.Host.NetworkMode)
	}
	if serviceSpec.Host.IpcMode != "container:shop-proxy-1" {
		t.Errorf("expected the ipc namespace of shop-proxy-1, got %s", serviceSpec.Host.IpcMode)
	}
	if serviceSpec.Host.PidMode != "container:shop-proxy-1" {
		t.Errorf("expected the pid namespace of shop-proxy-1, got %s", serviceSpec.Host.PidMode)
	}
}

func TestServiceExpose(t *testing.T) {
	tests := []struct {
		expose        string
		expectedPorts []string
	}{
		{expose: "8000", expectedPorts: []string{"8000/tcp"}},
		{expose: "8000/udp", expectedPorts: []string{"8000/udp"}},
		{expose: "8000-8002", expectedPorts: []string{"8000/tcp", "8001/tcp", "8002/tcp"}},
		{expose: "8000-8001/udp", expectedPorts: []string{"8000/udp", "8001/udp"}},
	}
	for _, tc := range tests {
		t.Run(tc.expose, func(t *testing.T) {
			serviceConfig := newService(func(serviceConfig *types.ServiceConfig) {
				serviceConfig.Expose = types.StringOrNumberList{tc.expose}
			})

			serviceSpec, err := convert.Service(&types.Project{Name: "shop"}, serviceConfig, nil)
			if err != nil {
				t.Fatal(err)
			}

			expectedPorts := network.PortSet{}
			for _, port := range tc.expectedPorts {
				expectedPorts[network.MustParsePort(port)] = struct{}{}
			}
			if !maps.Equal(serviceSpec.Config.ExposedPorts, expectedPorts) {
				t.Errorf("expected the ports %v, got %v", expectedPorts, serviceSpec.Config.ExposedPorts)
			}
		})
	}
}

// As docker compose, a port without a published one gets a free port of the host.
func TestServicePortWithoutPublished(t *testing.T) {
	serviceConfig := newService(func(serviceConfig *types.ServiceConfig) {
		serviceConfig.Ports = []types.ServicePortConfig{{Target: 80, Protocol: "tcp"}}
	})

	serviceSpec, err := convert.Service(&types.Project{Name: "shop"}, serviceConfig, nil)
	if err != nil {
		t.Fatal(err)
	}

	expectedBindings := []network.PortBinding{{}}
	if bindings := serviceSpec.Host.PortBindings[network.MustParsePort("80/tcp")]; !slices.Equal(bindings, expectedBindings) {
		t.Errorf("expected a port that Docker chooses, got %+v", bindings)
	}
}

func TestServiceRestartPolicy(t *testing.T) {
	attempts := uint64(3)
	delay := types.Duration(1)
	tests := []struct {
		name           string
		restart        string
		restartPolicy  *types.RestartPolicy
		expectedPolicy container.RestartPolicy
	}{
		{
			name:           "no policy",
			expectedPolicy: container.RestartPolicy{},
		},
		{
			name:           "restart with a number of attempts",
			restart:        "on-failure:3",
			expectedPolicy: container.RestartPolicy{Name: "on-failure", MaximumRetryCount: 3},
		},
		{
			name:           "a condition with a number of attempts",
			restartPolicy:  &types.RestartPolicy{Condition: "on-failure", MaxAttempts: &attempts},
			expectedPolicy: container.RestartPolicy{Name: "on-failure", MaximumRetryCount: 3},
		},
		{
			name:           "any",
			restartPolicy:  &types.RestartPolicy{Condition: "any", MaxAttempts: &attempts},
			expectedPolicy: container.RestartPolicy{Name: "always"},
		},
		{
			name:           "none",
			restartPolicy:  &types.RestartPolicy{Condition: "none"},
			expectedPolicy: container.RestartPolicy{Name: "no"},
		},
		{
			name:           "unless-stopped",
			restartPolicy:  &types.RestartPolicy{Condition: "unless-stopped"},
			expectedPolicy: container.RestartPolicy{Name: "unless-stopped"},
		},
		{
			name:           "a delay without a condition",
			restartPolicy:  &types.RestartPolicy{Delay: &delay},
			expectedPolicy: container.RestartPolicy{},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			serviceConfig := newService(func(serviceConfig *types.ServiceConfig) {
				serviceConfig.Restart = tc.restart
				if tc.restartPolicy != nil {
					serviceConfig.Deploy = &types.DeployConfig{RestartPolicy: tc.restartPolicy}
				}
			})

			serviceSpec, err := convert.Service(&types.Project{Name: "shop"}, serviceConfig, nil)
			if err != nil {
				t.Fatal(err)
			}
			if serviceSpec.Host.RestartPolicy != tc.expectedPolicy {
				t.Errorf("expected %+v, got %+v", tc.expectedPolicy, serviceSpec.Host.RestartPolicy)
			}
		})
	}
}

// docker compose does not send systempaths=unconfined: it empties the lists of the
// paths that Docker protects.
func TestServiceSecurityOptions(t *testing.T) {
	tests := []struct {
		name                  string
		securityOptions       []string
		expectedOptions       []string
		expectedMaskedPaths   []string
		expectedReadonlyPaths []string
	}{
		{
			name: "no option",
		},
		{
			name:            "an option of Docker",
			securityOptions: []string{"no-new-privileges", "seccomp=unconfined"},
			expectedOptions: []string{"no-new-privileges", "seccomp=unconfined"},
		},
		{
			name:                  "system paths",
			securityOptions:       []string{"systempaths=unconfined", "no-new-privileges"},
			expectedOptions:       []string{"no-new-privileges"},
			expectedMaskedPaths:   []string{},
			expectedReadonlyPaths: []string{},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			serviceConfig := newService(func(serviceConfig *types.ServiceConfig) {
				serviceConfig.SecurityOpt = tc.securityOptions
			})

			serviceSpec, err := convert.Service(&types.Project{Name: "shop"}, serviceConfig, nil)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(serviceSpec.Host.SecurityOpt, tc.expectedOptions) {
				t.Errorf("expected the options %q, got %q", tc.expectedOptions, serviceSpec.Host.SecurityOpt)
			}
			// An empty list and no list are not the same for Docker.
			if !reflect.DeepEqual(serviceSpec.Host.MaskedPaths, tc.expectedMaskedPaths) {
				t.Errorf("expected the masked paths %#v, got %#v", tc.expectedMaskedPaths, serviceSpec.Host.MaskedPaths)
			}
			if !reflect.DeepEqual(serviceSpec.Host.ReadonlyPaths, tc.expectedReadonlyPaths) {
				t.Errorf("expected the read-only paths %#v, got %#v", tc.expectedReadonlyPaths, serviceSpec.Host.ReadonlyPaths)
			}
		})
	}
}

// A CDI device, such as nvidia.com/gpu=0, is not a path of the host.
func TestServiceDevices(t *testing.T) {
	serviceConfig := newService(func(serviceConfig *types.ServiceConfig) {
		serviceConfig.Devices = []types.DeviceMapping{
			{Source: "/dev/ttyUSB0", Target: "/dev/ttyUSB0", Permissions: "rwm"},
			{Source: "nvidia.com/gpu=0", Target: "nvidia.com/gpu=0", Permissions: "rwm"},
			{Source: "vendor.com/net=nic-1", Target: "vendor.com/net=nic-1", Permissions: "rwm"},
		}
	})

	serviceSpec, err := convert.Service(&types.Project{Name: "shop"}, serviceConfig, nil)
	if err != nil {
		t.Fatal(err)
	}

	expectedDevices := []container.DeviceMapping{
		{PathOnHost: "/dev/ttyUSB0", PathInContainer: "/dev/ttyUSB0", CgroupPermissions: "rwm"},
	}
	if !slices.Equal(serviceSpec.Host.Devices, expectedDevices) {
		t.Errorf("expected the devices %+v, got %+v", expectedDevices, serviceSpec.Host.Devices)
	}
	expectedRequests := []container.DeviceRequest{
		{Driver: "cdi", DeviceIDs: []string{"nvidia.com/gpu=0", "vendor.com/net=nic-1"}},
	}
	if !reflect.DeepEqual(serviceSpec.Host.DeviceRequests, expectedRequests) {
		t.Errorf("expected the device requests %+v, got %+v", expectedRequests, serviceSpec.Host.DeviceRequests)
	}
}

func TestServicePublishedPort(t *testing.T) {
	tests := []struct {
		published     string
		expectedError string
	}{
		{published: "8080"},
		{published: "8000-8010"},
		{published: "many", expectedError: `published port "many": `},
		{published: "70000", expectedError: `published port "70000": `},
		{published: "8010-8000", expectedError: `published port "8010-8000": `},
	}
	for _, tc := range tests {
		t.Run(tc.published, func(t *testing.T) {
			serviceConfig := newService(func(serviceConfig *types.ServiceConfig) {
				serviceConfig.Ports = []types.ServicePortConfig{{Target: 80, Published: tc.published}}
			})

			serviceSpec, err := convert.Service(&types.Project{Name: "shop"}, serviceConfig, nil)

			if tc.expectedError != "" {
				if err == nil || !strings.Contains(err.Error(), tc.expectedError) {
					t.Errorf("expected the error %q, got %v", tc.expectedError, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			expectedBindings := []network.PortBinding{{HostPort: tc.published}}
			if bindings := serviceSpec.Host.PortBindings[network.MustParsePort("80/tcp")]; !slices.Equal(bindings, expectedBindings) {
				t.Errorf("expected %+v, got %+v", expectedBindings, bindings)
			}
		})
	}
}
