package swarm

import (
	"cmp"
	"strings"
	"testing"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/api/types/swarm"
	"github.com/stretchr/testify/assert"
)

// saveInSwarm returns the spec that the Docker API gives back for a spec that it was
// sent. It copies field by field what daemon/cluster/convert does in moby 28.5: what
// is not here is lost. The networks keep their name.
func saveInSwarm(sentSpec swarm.ServiceSpec) swarm.ServiceSpec {
	sentContainer := sentSpec.TaskTemplate.ContainerSpec
	savedContainer := &swarm.ContainerSpec{
		Image:           sentContainer.Image,
		Labels:          sentContainer.Labels,
		Command:         sentContainer.Command,
		Args:            sentContainer.Args,
		Hostname:        sentContainer.Hostname,
		Env:             sentContainer.Env,
		Dir:             sentContainer.Dir,
		User:            sentContainer.User,
		Groups:          sentContainer.Groups,
		StopSignal:      sentContainer.StopSignal,
		TTY:             sentContainer.TTY,
		OpenStdin:       sentContainer.OpenStdin,
		ReadOnly:        sentContainer.ReadOnly,
		Hosts:           sentContainer.Hosts,
		Secrets:         sentContainer.Secrets,
		Configs:         sentContainer.Configs,
		Isolation:       container.IsolationDefault,
		Init:            sentContainer.Init,
		Sysctls:         sentContainer.Sysctls,
		CapabilityAdd:   sentContainer.CapabilityAdd,
		CapabilityDrop:  sentContainer.CapabilityDrop,
		Ulimits:         sentContainer.Ulimits,
		OomScoreAdj:     sentContainer.OomScoreAdj,
		DNSConfig:       sentContainer.DNSConfig,
		StopGracePeriod: sentContainer.StopGracePeriod,
		Healthcheck:     sentContainer.Healthcheck,
	}
	if sentContainer.Isolation.IsHyperV() {
		savedContainer.Isolation = container.IsolationHyperV
	}
	if sentContainer.Isolation.IsProcess() {
		savedContainer.Isolation = container.IsolationProcess
	}
	for _, sentMount := range sentContainer.Mounts {
		savedMount := mount.Mount{
			Type:          mount.Type(strings.ToLower(string(sentMount.Type))),
			Source:        sentMount.Source,
			Target:        sentMount.Target,
			ReadOnly:      sentMount.ReadOnly,
			VolumeOptions: sentMount.VolumeOptions,
			TmpfsOptions:  sentMount.TmpfsOptions,
		}
		if sentMount.BindOptions != nil && sentMount.BindOptions.Propagation != "" {
			savedMount.BindOptions = &mount.BindOptions{
				Propagation: mount.Propagation(strings.ToLower(string(sentMount.BindOptions.Propagation))),
			}
		}
		savedContainer.Mounts = append(savedContainer.Mounts, savedMount)
	}

	savedSpec := swarm.ServiceSpec{
		Annotations: sentSpec.Annotations,
		TaskTemplate: swarm.TaskSpec{
			ContainerSpec: savedContainer,
			Resources:     sentSpec.TaskTemplate.Resources,
			Placement:     sentSpec.TaskTemplate.Placement,
			LogDriver:     sentSpec.TaskTemplate.LogDriver,
			Networks:      sentSpec.TaskTemplate.Networks,
			ForceUpdate:   sentSpec.TaskTemplate.ForceUpdate,
			Runtime:       swarm.RuntimeContainer,
		},
	}

	sentPolicy := sentSpec.TaskTemplate.RestartPolicy
	if sentPolicy != nil {
		savedSpec.TaskTemplate.RestartPolicy = &swarm.RestartPolicy{
			Condition:   cmp.Or(sentPolicy.Condition, swarm.RestartPolicyConditionAny),
			Delay:       sentPolicy.Delay,
			Window:      sentPolicy.Window,
			MaxAttempts: cmp.Or(sentPolicy.MaxAttempts, new(uint64(0))),
		}
	}

	switch {
	case sentSpec.Mode.Global != nil, sentSpec.Mode.GlobalJob != nil:
		savedSpec.Mode = sentSpec.Mode
	case sentSpec.Mode.ReplicatedJob != nil:
		maxConcurrent := cmp.Or(sentSpec.Mode.ReplicatedJob.MaxConcurrent, new(uint64(1)))
		savedSpec.Mode.ReplicatedJob = &swarm.ReplicatedJob{
			MaxConcurrent:    maxConcurrent,
			TotalCompletions: cmp.Or(sentSpec.Mode.ReplicatedJob.TotalCompletions, maxConcurrent),
		}
	default:
		savedSpec.Mode.Replicated = &swarm.ReplicatedService{
			Replicas: cmp.Or(sentSpec.Mode.Replicated.Replicas, new(uint64(1))),
		}
	}

	if sentSpec.UpdateConfig != nil {
		savedConfig := *sentSpec.UpdateConfig
		savedConfig.FailureAction = cmp.Or(savedConfig.FailureAction, swarm.UpdateFailureActionPause)
		savedConfig.Order = cmp.Or(savedConfig.Order, swarm.UpdateOrderStopFirst)
		savedSpec.UpdateConfig = &savedConfig
	}
	if sentSpec.RollbackConfig != nil {
		savedConfig := *sentSpec.RollbackConfig
		savedConfig.FailureAction = cmp.Or(savedConfig.FailureAction, swarm.UpdateFailureActionPause)
		savedConfig.Order = cmp.Or(savedConfig.Order, swarm.UpdateOrderStopFirst)
		savedSpec.RollbackConfig = &savedConfig
	}

	savedSpec.EndpointSpec = &swarm.EndpointSpec{Mode: sentSpec.EndpointSpec.Mode}
	for _, sentPort := range sentSpec.EndpointSpec.Ports {
		savedSpec.EndpointSpec.Ports = append(savedSpec.EndpointSpec.Ports, swarm.PortConfig{
			Name:          sentPort.Name,
			Protocol:      cmp.Or(network.IPProtocol(strings.ToLower(string(sentPort.Protocol))), network.TCP),
			PublishMode:   cmp.Or(swarm.PortConfigPublishMode(strings.ToLower(string(sentPort.PublishMode))), swarm.PortConfigPublishModeIngress),
			TargetPort:    sentPort.TargetPort,
			PublishedPort: sentPort.PublishedPort,
		})
	}
	return savedSpec
}

// A service that nobody changed has no changed field, whatever Swarm adds to its spec
// or removes from it.
func TestFindChangedFieldOfSavedSpec(t *testing.T) {
	delay := types.Duration(1)
	attempts := uint64(3)
	parallelism := uint64(2)
	testCases := map[string]func(web *types.ServiceConfig){
		"nothing": func(*types.ServiceConfig) {},
		"a restart policy without a condition": func(web *types.ServiceConfig) {
			web.Deploy = &types.DeployConfig{RestartPolicy: &types.RestartPolicy{Delay: &delay}}
		},
		"a restart policy with a condition": func(web *types.ServiceConfig) {
			web.Deploy = &types.DeployConfig{RestartPolicy: &types.RestartPolicy{Condition: "on-failure", MaxAttempts: &attempts}}
		},
		"the consistency of a volume": func(web *types.ServiceConfig) {
			web.Volumes = []types.ServiceVolumeConfig{{Type: "volume", Target: "/data", Consistency: "cached"}}
		},
		"a bind mount": func(web *types.ServiceConfig) {
			web.Volumes = []types.ServiceVolumeConfig{
				{Type: "bind", Source: "/a", Target: "/a", Bind: &types.ServiceVolumeBind{CreateHostPath: true}},
				{Type: "bind", Source: "/b", Target: "/b", Bind: &types.ServiceVolumeBind{Propagation: "RShared"}},
			}
		},
		"ports in capital letters, or without a protocol and a mode": func(web *types.ServiceConfig) {
			web.Ports = []types.ServicePortConfig{
				{Target: 80},
				{Target: 81, Protocol: "UDP", Mode: "HOST"},
			}
		},
		"an isolation in capital letters": func(web *types.ServiceConfig) {
			web.Isolation = "Process"
		},
		"an update config": func(web *types.ServiceConfig) {
			web.Deploy = &types.DeployConfig{
				UpdateConfig:   &types.UpdateConfig{Parallelism: &parallelism, Delay: delay},
				RollbackConfig: &types.UpdateConfig{Order: "start-first"},
			}
		},
		"a replicated job": func(web *types.ServiceConfig) {
			web.Deploy = &types.DeployConfig{Mode: "replicated-job"}
		},
		"a global service with resources": func(web *types.ServiceConfig) {
			web.Deploy = &types.DeployConfig{
				Mode:         "global",
				EndpointMode: "DNSRR",
				Resources:    types.Resources{Limits: &types.Resource{Pids: 100}, Reservations: &types.Resource{}},
				Placement:    types.Placement{Constraints: []string{"node.role == manager"}},
			}
		},
		"no init": func(web *types.ServiceConfig) {
			web.Init = new(bool)
			web.HealthCheck = &types.HealthCheckConfig{Test: []string{"CMD", "true"}}
			web.DNSSearch = []string{"example.internal"}
			web.Tmpfs = []string{"/run"}
		},
	}
	for name, change := range testCases {
		t.Run(name, func(t *testing.T) {
			specs := newSpecs(t, newWebProject("site", func(web *types.ServiceConfig, _ *types.Project) { change(web) }))
			savedSpec := saveInSwarm(copyServiceSpec(*specs.services["web"]))

			assert.Empty(t, findChangedField(specs, "web", savedSpec, nil))
		})
	}
}
