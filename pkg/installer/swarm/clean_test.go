package swarm

import (
	"testing"

	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/api/types/swarm"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sntns/nemo/pkg/installer"
)

func TestCleanJobRunsGillCleanOnceOnEveryMachine(t *testing.T) {
	project := &installer.Project{
		Installation:    installer.Installation{Stack: "demo", Bundle: "volume.data"},
		InvocationImage: "localhost:5000/ci/app@sha256:1111111111111111111111111111111111111111111111111111111111111111",
	}
	spec := cleanJob(project, installer.Cleaning{Repositories: []string{"localhost:5000/ci/app"}})
	assert.Equal(t, "demo_volume-data_clean", spec.Name)
	assert.Equal(t, swarm.ServiceMode{GlobalJob: &swarm.GlobalJob{}}, spec.Mode, "one task on each machine, run once")
	container := spec.TaskTemplate.ContainerSpec
	require.NotNil(t, container)
	assert.Equal(t, project.InvocationImage, container.Image, "the installer's own image")
	assert.Equal(t, []string{"/cnab/app/run"}, container.Command)
	assert.Equal(t, []string{"clean", "--repository", "localhost:5000/ci/app"}, container.Args)
	assert.Equal(t, []mount.Mount{{Type: mount.TypeBind, Source: "/var/run/docker.sock", Target: "/var/run/docker.sock"}}, container.Mounts)
	assert.Equal(t, swarm.RestartPolicyConditionNone, spec.TaskTemplate.RestartPolicy.Condition, "a machine that fails to clean is not cleaned again")
}
