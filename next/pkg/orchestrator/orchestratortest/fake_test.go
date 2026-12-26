package orchestratortest_test

import (
	"testing"

	"github.com/sntns/nemo/next/pkg/orchestrator"
	"github.com/sntns/nemo/next/pkg/orchestrator/orchestratortest"
	"github.com/sntns/nemo/next/pkg/target"
)

func TestFakeOrchestrator(t *testing.T) {
	orchestratortest.TestOrchestrator(t, func(*testing.T) orchestratortest.Harness {
		fakeTarget := orchestratortest.NewFakeTarget(target.Identity{Kind: "swarm", ID: "k2x9"})
		attachments := map[string][]target.Attachment{}
		return orchestratortest.Harness{
			Open: func(stackName string) orchestrator.Orchestrator {
				return fakeTarget.OpenStack(stackName)
			},
			AddInstallationNetwork: fakeTarget.AddInstallationNetwork,
			AddInstallationVolume:  fakeTarget.AddInstallationVolume,
			StartServiceOnNetwork: func(networkName string, service target.Attachment) {
				attachments[networkName] = append(attachments[networkName], service)
				fakeTarget.AttachToNetwork(networkName, attachments[networkName]...)
			},
			StartService: func(service target.Attachment, lines string, isJob bool) {
				state := "running"
				if isJob {
					state = "complete"
				}
				fakeTarget.AddService(service.Stack, orchestrator.Service{
					Installation: service.Installation,
					Name:         service.Service,
					State:        state,
					Running:      1,
					Desired:      1,
				}, lines)
			},
		}
	})
}
