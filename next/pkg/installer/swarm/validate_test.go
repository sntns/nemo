package swarm

import (
	"strings"
	"testing"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sntns/nemo/next/pkg/installer"
)

func TestValidateErrors(t *testing.T) {
	web := types.ServiceConfig{Name: "web"}
	web.Image = "nginx"
	web.Ports = []types.ServicePortConfig{{Target: 80, Published: "8080", HostIP: "127.0.0.1"}}
	web.Volumes = []types.ServiceVolumeConfig{
		{Type: types.VolumeTypeBind, Source: "/srv/data", Target: "/srv/data"},
		{Type: types.VolumeTypeBind, Source: "/cnab/app/data", Target: "/data"},
		{Type: types.VolumeTypeBind, Source: "./data", Target: "/data"},
	}
	longName := "demo_a_name_that_is_too_long_for_swarm_once_it_has_its_hash"
	project := &types.Project{
		Name:       "demo",
		WorkingDir: "/cnab/app",
		Services:   types.Services{"web": web},
		Configs: types.Configs{
			"page": {Name: "demo_page", Content: "hello", TemplateDriver: "golang"},
			"long": {Name: longName, Content: "hello"},
		},
		Secrets: types.Secrets{
			"token": {Name: "demo_token", Content: "hunter2", Driver: "vault"},
			"long":  {Name: longName, Content: "hunter2"},
		},
	}

	err := validateProject(project).Err()

	require.Error(t, err)
	assert.Contains(t, err.Error(), "services.web.ports[0].host_ip")
	assert.NotContains(t, err.Error(), "services.web.volumes[0]")
	assert.Contains(t, err.Error(), "services.web.volumes[1].source: a bind mount needs an absolute path on the host")
	assert.Contains(t, err.Error(), "services.web.volumes[2].source: a bind mount needs an absolute path on the host")
	assert.Contains(t, err.Error(), "configs.page.template_driver")
	assert.Contains(t, err.Error(), "configs.long.name: "+longName+" has 74 characters with its content hash")
	assert.Contains(t, err.Error(), "secrets.token.driver")
	assert.Contains(t, err.Error(), "secrets.long.name: "+longName+" has 74 characters with its content hash")
}

// nemo, or the user, created an external network: gill does not.
func TestValidateNetworks(t *testing.T) {
	enableIPv6 := true
	network := types.NetworkConfig{
		Name:       "shop_back",
		EnableIPv6: &enableIPv6,
	}
	project := &types.Project{
		Name:     "shop",
		Networks: types.Networks{"back": network},
	}
	err := validateProject(project).Err()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "networks.back.enable_ipv6: not supported by Swarm")

	network.External = true
	project.Networks["back"] = network
	require.NoError(t, validateProject(project).Err())
}

func TestValidateRestart(t *testing.T) {
	attempts := uint64(3)
	testCases := map[string]struct {
		deploy  *types.DeployConfig
		refused bool
	}{
		"restart alone": {
			deploy:  nil,
			refused: true,
		},
		"restart that the loader fills from deploy.restart_policy": {
			deploy: &types.DeployConfig{
				RestartPolicy: &types.RestartPolicy{Condition: "on-failure", MaxAttempts: &attempts},
			},
			refused: false,
		},
	}
	for name, testCase := range testCases {
		t.Run(name, func(t *testing.T) {
			api := types.ServiceConfig{Name: "api"}
			api.Image = "nginx"
			api.Restart = "on-failure:3"
			api.Deploy = testCase.deploy
			project := &types.Project{
				Name:     "demo",
				Services: types.Services{"api": api},
			}

			err := validateProject(project).Err()

			if !testCase.refused {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Contains(t, err.Error(), "services.api.restart")
		})
	}
}

// gill validates before it deploys, and nemo before it runs gill.
func TestDeployerValidate(t *testing.T) {
	web := types.ServiceConfig{Name: "web"}
	web.Image = "nginx"
	web.Privileged = true
	project := &installer.Project{
		Compose: &types.Project{
			Name:     "shop",
			Services: types.Services{"web": web},
		},
	}
	require.ErrorContains(t, (&Deployer{}).Validate(project), "services.web.privileged")
	require.ErrorContains(t, Validate(project), "services.web.privileged")
}

// Swarm ignores these settings without a word: the bundle is refused instead.
func TestValidateUnsupportedOptions(t *testing.T) {
	testCases := map[string]struct {
		change        func(web *types.ServiceConfig)
		expectedError string
	}{
		"links": {
			change:        func(web *types.ServiceConfig) { web.Links = []string{"database"} },
			expectedError: "services.web.links: not supported by Swarm",
		},
		"network_mode": {
			change:        func(web *types.ServiceConfig) { web.NetworkMode = "host" },
			expectedError: "services.web.network_mode: not supported by Swarm",
		},
		"devices": {
			change: func(web *types.ServiceConfig) {
				web.Devices = []types.DeviceMapping{{Source: "/dev/ttyUSB0", Target: "/dev/ttyUSB0"}}
			},
			expectedError: "services.web.devices: not supported by Swarm",
		},
		"ipc": {
			change:        func(web *types.ServiceConfig) { web.Ipc = "host" },
			expectedError: "services.web.ipc: not supported by Swarm",
		},
		"shm_size": {
			change:        func(web *types.ServiceConfig) { web.ShmSize = 1 << 20 },
			expectedError: "services.web.shm_size: not supported by Swarm",
		},
		"security_opt": {
			change:        func(web *types.ServiceConfig) { web.SecurityOpt = []string{"no-new-privileges"} },
			expectedError: "services.web.security_opt: not supported by Swarm",
		},
		"cpus": {
			change:        func(web *types.ServiceConfig) { web.CPUS = 0.5 },
			expectedError: "services.web.cpus: not supported by Swarm: use deploy.resources",
		},
		"tmpfs with options": {
			change:        func(web *types.ServiceConfig) { web.Tmpfs = []string{"/run:size=1m"} },
			expectedError: "services.web.tmpfs[0]: options are not supported by Swarm: use a tmpfs volume",
		},
	}
	for name, testCase := range testCases {
		t.Run(name, func(t *testing.T) {
			web := types.ServiceConfig{Name: "web"}
			web.Image = "nginx"
			testCase.change(&web)
			project := &types.Project{
				Name:     "shop",
				Services: types.Services{"web": web},
			}

			require.EqualError(t, validateProject(project).Err(), testCase.expectedError)
		})
	}
}

func TestValidateServiceNameLength(t *testing.T) {
	newProject := func(serviceName string) *types.Project {
		service := types.ServiceConfig{Name: serviceName}
		service.Image = "nginx"
		return &types.Project{
			Name:     "shop",
			Services: types.Services{serviceName: service},
		}
	}

	require.NoError(t, validateProject(newProject(strings.Repeat("a", 58))).Err())
	err := validateProject(newProject(strings.Repeat("a", 59))).Err()
	require.ErrorContains(t, err, "has 64 characters, but Swarm allows 63: use a shorter stack name")
}
