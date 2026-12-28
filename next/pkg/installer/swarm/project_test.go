package swarm

import (
	"strings"
	"testing"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sntns/nemo/next/pkg/installer"
	"github.com/sntns/nemo/next/pkg/labels"
)

// newWebProject returns the project of an installation that has the service web.
func newWebProject(installationName string, edit func(*types.ServiceConfig, *types.Project)) *installer.Project {
	web := types.ServiceConfig{Name: "web"}
	web.Image = "nginx:1"
	web.Networks = map[string]*types.ServiceNetworkConfig{"default": nil}
	composeProject := &types.Project{
		Name: "shop",
		Networks: types.Networks{
			"default": {Name: "shop_default", External: true},
		},
	}
	if edit != nil {
		edit(&web, composeProject)
	}
	composeProject.Services = types.Services{"web": web}
	return &installer.Project{
		Installation: installer.Installation{
			Stack:  "shop",
			Name:   installationName,
			Bundle: "nginx",
		},
		Compose: composeProject,
	}
}

func newSpecs(t *testing.T, project *installer.Project) installationSpecs {
	t.Helper()
	specs, err := newInstallationSpecs(project)
	require.NoError(t, err)
	return specs
}

func addSecret(content string) func(*types.ServiceConfig, *types.Project) {
	return func(web *types.ServiceConfig, composeProject *types.Project) {
		web.Secrets = []types.ServiceSecretConfig{{Source: "token"}}
		composeProject.Secrets = types.Secrets{"token": {Name: "shop_token", Content: content}}
	}
}

func addMissingSecret(web *types.ServiceConfig, composeProject *types.Project) {
	web.Secrets = []types.ServiceSecretConfig{{Source: "token"}}
	composeProject.Secrets = types.Secrets{"token": {Name: "shop_token", Environment: "TOKEN"}}
}

// Swarm does not change a config: another content is another config. That of
// another installation is another too, even with the same content.
func TestFormatConfigName(t *testing.T) {
	siteProject := newWebProject("site", nil)
	adminProject := newWebProject("admin", nil)
	config := types.ConfigObjConfig{Name: "shop_page", Content: "one"}
	otherConfig := types.ConfigObjConfig{Name: "shop_page", Content: "two"}
	missingConfig := types.ConfigObjConfig{Name: "shop_page", Environment: "PAGE"}
	externalConfig := types.ConfigObjConfig{Name: "page", External: true}

	configName := formatConfigName(siteProject, config)

	assert.True(t, strings.HasPrefix(configName, "shop_page-"), configName)
	assert.Len(t, configName, len("shop_page-")+14)
	assert.Equal(t, configName, formatConfigName(siteProject, config), "the same content")
	assert.NotEqual(t, configName, formatConfigName(siteProject, otherConfig), "another content")
	assert.NotEqual(t, configName, formatConfigName(adminProject, config), "another installation")
	assert.Equal(t, "shop_page-", formatConfigName(siteProject, missingConfig))
	assert.Equal(t, "page", formatConfigName(siteProject, externalConfig))
}

// Swarm does not change a secret: another content is another secret. That of
// another installation is another too, even with the same content.
func TestFormatSecretName(t *testing.T) {
	siteProject := newWebProject("site", nil)
	adminProject := newWebProject("admin", nil)
	secret := types.SecretConfig{Name: "shop_token", Content: "one"}
	otherSecret := types.SecretConfig{Name: "shop_token", Content: "two"}
	missingSecret := types.SecretConfig{Name: "shop_token", Environment: "TOKEN"}
	externalSecret := types.SecretConfig{Name: "token", External: true}

	secretName := formatSecretName(siteProject, secret)

	assert.True(t, strings.HasPrefix(secretName, "shop_token-"), secretName)
	assert.Len(t, secretName, len("shop_token-")+14)
	assert.Equal(t, secretName, formatSecretName(siteProject, secret), "the same content")
	assert.NotEqual(t, secretName, formatSecretName(siteProject, otherSecret), "another content")
	assert.NotEqual(t, secretName, formatSecretName(adminProject, secret), "another installation")
	assert.Equal(t, "shop_token-", formatSecretName(siteProject, missingSecret))
	assert.Equal(t, "token", formatSecretName(siteProject, externalSecret))
}

// A volume that nemo made is the stack's on every machine where Swarm makes it
// again, with its driver.
func TestLabelsOfAStackVolume(t *testing.T) {
	project := newWebProject("site", func(web *types.ServiceConfig, composeProject *types.Project) {
		web.Volumes = []types.ServiceVolumeConfig{
			{Type: "volume", Source: "own", Target: "/own"},
			{Type: "volume", Source: "shared", Target: "/shared"},
		}
		composeProject.Volumes = types.Volumes{
			"own":    {Name: "shop_own"},
			"shared": {Name: "library", Driver: "nfs", Labels: types.Labels{"backup": "daily", labels.Stack: "blog"}},
		}
	})
	project.StackVolumes = map[string]bool{"shared": true}

	specs := newSpecs(t, project)

	require.Len(t, specs.volumes, 1)
	assert.Equal(t, "shop_own", specs.volumes[0].Name)
	assert.Equal(t, "site", specs.volumes[0].Labels[labels.Installation])

	mounts := specs.services["web"].TaskTemplate.ContainerSpec.Mounts
	require.Len(t, mounts, 2)
	assert.Equal(t, "site", mounts[0].VolumeOptions.Labels[labels.Installation])
	assert.Equal(t, map[string]string{
		"backup":                     "daily",
		"com.docker.stack.namespace": "shop",
		labels.Stack:                 "shop",
	}, mounts[1].VolumeOptions.Labels)
	assert.Equal(t, "nfs", mounts[1].VolumeOptions.DriverConfig.Name)
}
