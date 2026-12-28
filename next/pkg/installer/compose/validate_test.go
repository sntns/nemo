package compose

import (
	"slices"
	"strings"
	"testing"

	"github.com/compose-spec/compose-go/v2/types"

	"github.com/sntns/nemo/next/pkg/event"
)

// What only Swarm has does not stop a bundle that is for both: it is a warning.
func TestValidateWarnings(t *testing.T) {
	project := newWebProject(func(web *types.ServiceConfig, _ *types.Project) {
		web.Deploy = &types.DeployConfig{
			Placement:    types.Placement{Constraints: []string{"node.role==manager"}},
			UpdateConfig: &types.UpdateConfig{},
			Labels:       types.Labels{"tier": "back"},
		}
	})
	var events event.Recorder

	problems := validateProject(project.Compose)
	problems.EmitWarnings(&events)

	if err := problems.Err(); err != nil {
		t.Errorf("expected no error, got %v", err)
	}
	warnings := events.Events()
	var warningResources []string
	for _, warning := range warnings {
		if warning.Kind != event.Warning {
			t.Errorf("expected only warnings, got %+v", warning)
		}
		warningResources = append(warningResources, warning.Resource)
	}
	slices.Sort(warningResources)
	expectedResources := []string{"services.web.deploy.labels", "services.web.deploy.placement", "services.web.deploy.update_config"}
	if !slices.Equal(warningResources, expectedResources) {
		t.Errorf("expected warnings on %q, got %q", expectedResources, warningResources)
	}
}

func TestValidateErrors(t *testing.T) {
	project := newWebProject(func(web *types.ServiceConfig, composeProject *types.Project) {
		web.ContainerName = "web"
		web.Links = []string{"database"}
		web.Gpus = []types.DeviceRequest{{Count: 1}}
		web.Deploy = &types.DeployConfig{Mode: "global"}
		web.Volumes = []types.ServiceVolumeConfig{
			{Type: types.VolumeTypeBind, Source: "/cnab/app/data", Target: "/data"},
		}
		composeProject.Configs = types.Configs{"page": {External: true}}
		composeProject.Secrets = types.Secrets{"token": {External: true, Driver: "vault"}}
	})

	err := (&Deployer{}).Validate(project)
	if err == nil {
		t.Fatal("expected an error")
	}

	expectedProblems := []string{
		"services.web.container_name",
		"services.web.links: not supported: legacy links, use networks",
		"services.web.gpus: not supported by Compose",
		"services.web.deploy.mode",
		"services.web.volumes[0].source: a bind mount needs an absolute path",
		"configs.page.external: not supported: configs are files copied into the containers",
		"secrets.token.external: not supported: secrets are files copied into the containers",
		"secrets.token.driver: not supported by Compose",
	}
	for _, expectedProblem := range expectedProblems {
		if !strings.Contains(err.Error(), expectedProblem) {
			t.Errorf("expected the problem %q, got %v", expectedProblem, err)
		}
	}
}

func TestValidateHostOptions(t *testing.T) {
	addToken := func(target string) func(*types.ServiceConfig, *types.Project) {
		return func(web *types.ServiceConfig, composeProject *types.Project) {
			web.ReadOnly = true
			web.Secrets = []types.ServiceSecretConfig{{Source: "token", Target: target}}
			composeProject.Secrets = types.Secrets{"token": {Content: "one"}}
			composeProject.Volumes = types.Volumes{"data": {Name: "shop_data"}}
			web.Volumes = []types.ServiceVolumeConfig{
				{Type: types.VolumeTypeVolume, Source: "data", Target: "/data"},
				{Type: types.VolumeTypeVolume, Source: "data", Target: "/data/archive", ReadOnly: true},
				{Type: types.VolumeTypeTmpfs, Target: "/scratch"},
			}
			web.Tmpfs = []string{"/run"}
		}
	}
	const readOnlyProblem = "services.web.read_only: a config or a secret cannot be copied to %s in a read-only container: remove read_only, or give a target in a writable volume"
	testCases := map[string]struct {
		change        func(*types.ServiceConfig, *types.Project)
		expectedError string
	}{
		"a read-only service without a file": {
			change: func(web *types.ServiceConfig, _ *types.Project) { web.ReadOnly = true },
		},
		"a file in a read-only service": {
			change:        addToken("/etc/token"),
			expectedError: strings.ReplaceAll(readOnlyProblem, "%s", "/etc/token"),
		},
		"a file in a writable volume of a read-only service": {
			change: addToken("/data/token"),
		},
		"a file in a folder whose name starts like that of a volume": {
			change:        addToken("/database/token"),
			expectedError: strings.ReplaceAll(readOnlyProblem, "%s", "/database/token"),
		},
		"a file in a read-only volume of a read-only service": {
			change:        addToken("/data/archive/token"),
			expectedError: strings.ReplaceAll(readOnlyProblem, "%s", "/data/archive/token"),
		},
		// Docker mounts an empty tmpfs when the container starts: the file would be
		// lost.
		"a file in a tmpfs of a read-only service": {
			change:        addToken("/scratch/token"),
			expectedError: strings.ReplaceAll(readOnlyProblem, "%s", "/scratch/token"),
		},
		"a secret in /run/secrets, under a tmpfs": {
			change:        addToken(""),
			expectedError: strings.ReplaceAll(readOnlyProblem, "%s", "/run/secrets/token"),
		},
		"a seccomp profile of Docker": {
			change: func(web *types.ServiceConfig, _ *types.Project) {
				web.SecurityOpt = []string{"seccomp=unconfined", "seccomp:builtin", "no-new-privileges", "label=disable"}
			},
		},
		"a seccomp profile in a file": {
			change: func(web *types.ServiceConfig, _ *types.Project) {
				web.SecurityOpt = []string{"seccomp=profile.json"}
			},
			expectedError: "services.web.security_opt: seccomp=profile.json is not supported: a bundle cannot use a file of the host, use seccomp=builtin or seccomp=unconfined",
		},
		"a security option without a value": {
			change: func(web *types.ServiceConfig, _ *types.Project) {
				web.SecurityOpt = []string{"seccomp"}
			},
			expectedError: "services.web.security_opt: seccomp is invalid: expected NAME=VALUE",
		},
		"the network of a service without a replica": {
			change: func(web *types.ServiceConfig, _ *types.Project) {
				web.Networks = nil
				web.NetworkMode = "service:database"
			},
			expectedError: "services.web.network_mode: service database has no replica: its first container is needed",
		},
		"the volumes of a service without a replica": {
			change: func(web *types.ServiceConfig, _ *types.Project) {
				web.VolumesFrom = []string{"container:backup", "database:ro"}
			},
			expectedError: "services.web.volumes_from: service database has no replica: its first container is needed",
		},
		"the uts namespace of a service": {
			change: func(web *types.ServiceConfig, _ *types.Project) {
				web.Uts = "service:database"
			},
			expectedError: "services.web.uts: not supported by Compose: only host is supported",
		},
		"the cgroup namespace of a service": {
			change: func(web *types.ServiceConfig, _ *types.Project) {
				web.Cgroup = "service:database"
			},
			expectedError: "services.web.cgroup: not supported by Compose: only host and private are supported",
		},
	}
	for name, testCase := range testCases {
		t.Run(name, func(t *testing.T) {
			database := types.ServiceConfig{Name: "database", Scale: new(int)}
			database.Image = "postgres:17"
			project := newWebProject(testCase.change)
			project.Compose.Services["database"] = database

			err := (&Deployer{}).Validate(project)

			errorText := ""
			if err != nil {
				errorText = err.Error()
			}
			if errorText != testCase.expectedError {
				t.Errorf("expected the error %q, got %q", testCase.expectedError, errorText)
			}
		})
	}
}
