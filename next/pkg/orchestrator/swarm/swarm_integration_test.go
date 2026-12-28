//go:build integration

package swarm_test

import (
	"errors"
	"strings"
	"testing"

	api "github.com/moby/moby/api/types/swarm"
	"github.com/moby/moby/client"

	"github.com/sntns/nemo/next/internal/testutil/daemon"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/labels"
	"github.com/sntns/nemo/next/pkg/orchestrator"
	"github.com/sntns/nemo/next/pkg/orchestrator/orchestratortest"
	"github.com/sntns/nemo/next/pkg/orchestrator/swarm"
	"github.com/sntns/nemo/next/pkg/plugin"
	"github.com/sntns/nemo/next/pkg/target"
)

func TestOrchestrator(t *testing.T) {
	oneNodeDaemon := startOneNodeSwarm(t)
	orchestratortest.TestOrchestrator(t, func(t *testing.T) orchestratortest.Harness {
		env := newSwarmEnv(t)
		return orchestratortest.Harness{
			Open: func(stackName string) orchestrator.Orchestrator {
				return env.openStack(stackName)
			},
			OpenOnOneMachine: func(stackName string) orchestrator.Orchestrator {
				openedOrchestrator, err := swarm.Open(plugin.Config{
					Stack:    stackName,
					Endpoint: oneNodeDaemon.Endpoint(),
					Events:   event.Discard,
				})
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = openedOrchestrator.Close() })
				return openedOrchestrator
			},
			AddInstallationNetwork: func(stackName, installation string, network target.Network) {
				options := client.NetworkCreateOptions{Driver: "overlay"}
				if stackName != "" {
					options.Labels = map[string]string{
						labels.Stack:        stackName,
						labels.Installation: installation,
					}
				}
				if _, err := env.managerClient.NetworkCreate(t.Context(), network.Name, options); err != nil {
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
				if _, err := env.managerClient.VolumeCreate(t.Context(), options); err != nil {
					t.Fatal(err)
				}
			},
			StartServiceOnNetwork: func(networkName string, service target.Attachment) {
				env.waitForTasks(env.createService(newServiceSpec(networkName, service)))
			},
			StartService: func(service target.Attachment, lines string, isJob bool) {
				serviceSpec := newServiceSpec("", service)
				// Two installations may have a service of the same name.
				serviceSpec.Name = service.Stack + "_" + service.Installation + "_" + service.Service
				printCommand := "printf '" + strings.ReplaceAll(lines, "\n", `\n`) + "'"
				if isJob {
					serviceSpec.Mode = api.ServiceMode{ReplicatedJob: &api.ReplicatedJob{}}
					serviceSpec.TaskTemplate.ContainerSpec.Command = []string{"sh", "-c", printCommand}
				} else {
					serviceSpec.TaskTemplate.ContainerSpec.Command = []string{"sh", "-c", printCommand + "; " + waitCommand}
				}
				env.waitForTasks(env.createService(serviceSpec))
			},
		}
	})
}

// startOneNodeSwarm starts another Docker, whose Swarm has no other node.
func startOneNodeSwarm(t *testing.T) *daemon.Daemon {
	t.Helper()
	oneNodeDaemon, err := daemon.Start(t.Context(), daemon.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := oneNodeDaemon.Stop(); err != nil {
			t.Error(err)
		}
	})
	if err := oneNodeDaemon.InitSwarm(t.Context()); err != nil {
		t.Fatal(err)
	}
	return oneNodeDaemon
}

func TestGetIdentityOfWorker(t *testing.T) {
	openedOrchestrator, err := swarm.Open(plugin.Config{
		Stack:    "shop",
		Endpoint: workerDaemon.Endpoint(),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = openedOrchestrator.Close() }()

	_, err = openedOrchestrator.GetIdentity(t.Context())
	if !errors.Is(err, errdefs.ErrPrecondition) {
		t.Fatalf("expected a precondition that is not met, got %v", err)
	}
	if !strings.Contains(err.Error(), "give the address of a manager") {
		t.Errorf("expected the error to ask for a manager, got %v", err)
	}
}
