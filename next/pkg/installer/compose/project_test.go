package compose

import (
	"testing"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/moby/moby/api/types/container"

	"github.com/sntns/nemo/next/pkg/installer"
	"github.com/sntns/nemo/next/pkg/installer/compose/convert"
	"github.com/sntns/nemo/next/pkg/labels"
)

// newWebProject returns the project of an installation that has the service web.
func newWebProject(edit func(*types.ServiceConfig, *types.Project)) *installer.Project {
	web := types.ServiceConfig{Name: "web"}
	web.Image = "nginx:1"
	web.Networks = map[string]*types.ServiceNetworkConfig{"default": nil}
	composeProject := &types.Project{
		Name:       "shop",
		WorkingDir: "/cnab/app",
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
			Stack:    "shop",
			Name:     "site",
			Bundle:   "nginx",
			Version:  "1.0.0",
			Revision: "01",
		},
		Compose: composeProject,
	}
}

func newWebService(t *testing.T, project *installer.Project) *convert.ServiceSpec {
	t.Helper()
	specs, err := newInstallationSpecs(project)
	if err != nil {
		t.Fatal(err)
	}
	return specs.services["web"]
}

func addSecret(content string) func(*types.ServiceConfig, *types.Project) {
	return func(web *types.ServiceConfig, composeProject *types.Project) {
		web.Secrets = []types.ServiceSecretConfig{{Source: "token"}}
		composeProject.Secrets = types.Secrets{"token": {Content: content}}
	}
}

func addMissingSecret(web *types.ServiceConfig, composeProject *types.Project) {
	web.Secrets = []types.ServiceSecretConfig{{Source: "token"}}
	composeProject.Secrets = types.Secrets{"token": {Environment: "TOKEN"}}
}

// A new version or revision alone restarts nothing. io.cnab.status is not given
// the content of the secrets, and compares the rest.
func TestIsCreatedFromSpec(t *testing.T) {
	existingContainer := container.Summary{
		Labels: map[string]string{
			labels.Hash: newWebService(t, newWebProject(addSecret("one"))).Hash,
		},
	}

	otherVersion := newWebProject(addSecret("one"))
	otherVersion.Version = "1.1.0"
	otherVersion.Revision = "02"

	testCases := map[string]struct {
		project  *installer.Project
		expected bool
	}{
		"another version": {
			project:  otherVersion,
			expected: true,
		},
		"another secret": {
			project:  newWebProject(addSecret("two")),
			expected: false,
		},
		"a secret whose content is missing": {
			project:  newWebProject(addMissingSecret),
			expected: true,
		},
		"another image, and a secret whose content is missing": {
			project: newWebProject(func(web *types.ServiceConfig, composeProject *types.Project) {
				addMissingSecret(web, composeProject)
				web.Image = "nginx:2"
			}),
			expected: false,
		},
	}
	for name, testCase := range testCases {
		t.Run(name, func(t *testing.T) {
			serviceSpec := newWebService(t, testCase.project)
			if isCreated := isCreatedFromSpec(serviceSpec, existingContainer); isCreated != testCase.expected {
				t.Errorf("expected %t, got %t", testCase.expected, isCreated)
			}
		})
	}
}

// A job that Docker is to restart always would never end.
func TestRestartPolicyOfAJob(t *testing.T) {
	testCases := map[string]container.RestartPolicyMode{
		"any":        "on-failure",
		"on-failure": "on-failure",
		"none":       "no",
	}
	for condition, expectedPolicy := range testCases {
		t.Run(condition, func(t *testing.T) {
			job := newWebService(t, newWebProject(func(web *types.ServiceConfig, _ *types.Project) {
				web.Deploy = &types.DeployConfig{
					Mode:          "replicated-job",
					RestartPolicy: &types.RestartPolicy{Condition: condition},
				}
			}))
			if !job.IsJob {
				t.Error("expected a job")
			}
			if job.Condition != convert.Completed {
				t.Errorf("expected to wait until it is %s, got %s", convert.Completed, job.Condition)
			}
			if job.Host.RestartPolicy.Name != expectedPolicy {
				t.Errorf("expected the restart policy %s, got %s", expectedPolicy, job.Host.RestartPolicy.Name)
			}
		})
	}
}
