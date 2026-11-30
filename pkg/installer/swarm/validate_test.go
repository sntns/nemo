package swarm

import (
	"testing"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestValidate_errors(t *testing.T) {
	t.Parallel()

	web := types.ServiceConfig{Name: "web"}
	web.Image = "nginx"
	web.Ports = []types.ServicePortConfig{{Target: 80, Published: "8080", HostIP: "127.0.0.1"}}
	project := &types.Project{
		Name:     "demo",
		Services: types.Services{"web": web},
		Configs:  types.Configs{"page": {Name: "demo_page", Content: "hello", TemplateDriver: "golang"}},
	}

	err := validate(project).Err()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "services.web.ports[0].host_ip")
	assert.Contains(t, err.Error(), "configs.page.template_driver")
	assert.Empty(t, validate(project).Warnings())
}

func TestValidate_restart(t *testing.T) {
	t.Parallel()

	attempts := uint64(3)
	for _, tc := range []struct {
		name    string
		deploy  *types.DeployConfig
		refused bool
	}{
		{"alone", nil, true},
		{"carried from deploy.restart_policy", &types.DeployConfig{RestartPolicy: &types.RestartPolicy{Condition: "on-failure", MaxAttempts: &attempts}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			api := types.ServiceConfig{Name: "api", Restart: "on-failure:3", Deploy: tc.deploy}
			api.Image = "nginx"
			err := validate(&types.Project{Name: "demo", Services: types.Services{"api": api}}).Err()
			if tc.refused {
				require.Error(t, err)
				assert.Contains(t, err.Error(), "services.api.restart")
			} else {
				assert.NoError(t, err)
			}
		})
	}
}
