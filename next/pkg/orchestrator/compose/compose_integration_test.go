//go:build integration

package compose_test

import (
	"testing"

	"github.com/moby/moby/client"

	"github.com/sntns/nemo/next/pkg/labels"
	"github.com/sntns/nemo/next/pkg/orchestrator"
	"github.com/sntns/nemo/next/pkg/orchestrator/orchestratortest"
	"github.com/sntns/nemo/next/pkg/target"
)

func TestOrchestrator(t *testing.T) {
	orchestratortest.TestOrchestrator(t, func(t *testing.T) orchestratortest.Harness {
		env := newDockerEnv(t)
		return orchestratortest.Harness{
			Open: func(stackName string) orchestrator.Orchestrator {
				return env.openStack(stackName)
			},
			AddInstallationNetwork: func(stackName, installation string, network target.Network) {
				options := client.NetworkCreateOptions{}
				if stackName != "" {
					options.Labels = map[string]string{
						labels.Stack:        stackName,
						labels.Installation: installation,
					}
				}
				if _, err := env.dockerClient.NetworkCreate(t.Context(), network.Name, options); err != nil {
					t.Fatal(err)
				}
			},
			AddInstallationVolume: func(stackName, installation string, volume target.Volume) {
				options := client.VolumeCreateOptions{Name: volume.Name}
				if stackName != "" {
					options.Labels = map[string]string{
						labels.Stack:        stackName,
						labels.Installation: installation,
					}
				}
				if _, err := env.dockerClient.VolumeCreate(t.Context(), options); err != nil {
					t.Fatal(err)
				}
			},
			StartServiceOnNetwork: func(networkName string, service target.Attachment) {
				env.runContainer(newContainerOptions(networkName, service))
			},
			StartService: func(service target.Attachment, lines string, isJob bool) {
				options := newContainerOptions("", service)
				// Two installations may have a service of the same name.
				options.Name = service.Stack + "-" + service.Installation + "-" + service.Service + "-1"
				options.Config.Cmd = formatPrintCommand(lines, isJob)
				env.runContainer(options)
			},
		}
	})
}
