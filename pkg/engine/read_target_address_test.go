package engine

import (
	"testing"

	"github.com/sntns/nemo/pkg/orchestrator/orchestratortest"
	"github.com/sntns/nemo/pkg/plugin"
	"github.com/sntns/nemo/pkg/records"
	"github.com/sntns/nemo/pkg/target"
)

func TestReadTargetAddress(t *testing.T) {
	for _, test := range []struct {
		name            string
		endpoint        target.Endpoint
		expectedAddress target.Address
	}{
		{
			name:            "a host",
			endpoint:        target.Endpoint{Host: "ssh://deploy@vm1:22"},
			expectedAddress: target.Address{Host: "ssh://deploy@vm1:22"},
		},
		{
			name:            "a host with a password",
			endpoint:        target.Endpoint{Host: "ssh://ana:s3cret@vm1"},
			expectedAddress: target.Address{Host: "ssh://ana@vm1"},
		},
		{
			name:            "a host with tokens",
			endpoint:        target.Endpoint{Host: "tcp://s3cret@vm1:2376/s3cret?token=s3cret#s3cret"},
			expectedAddress: target.Address{Host: "tcp://vm1:2376"},
		},
		{
			name:            "a host without a scheme",
			endpoint:        target.Endpoint{Host: "ana:s3cret@vm1:2376"},
			expectedAddress: target.Address{},
		},
		{
			name:            "a socket",
			endpoint:        target.Endpoint{Host: "unix:///run/user/1000/docker.sock"},
			expectedAddress: target.Address{Host: "unix:///run/user/1000/docker.sock"},
		},
		{
			name:            "a named pipe",
			endpoint:        target.Endpoint{Host: "npipe:////./pipe/docker_engine"},
			expectedAddress: target.Address{Host: "npipe:////./pipe/docker_engine"},
		},
		{
			name:            "a host that is not a URL",
			endpoint:        target.Endpoint{Host: "tcp://ana:s3%cret@vm1:2376"},
			expectedAddress: target.Address{},
		},
		{
			name:            "a context",
			endpoint:        target.Endpoint{Context: "prod"},
			expectedAddress: target.Address{Context: "prod"},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			fakeTarget := orchestratortest.NewFakeTarget(records.TargetID{Kind: "swarm", ID: "k2x9"})
			fakeOrchestrator, err := fakeTarget.Open(plugin.Config{Stack: "shop", Endpoint: test.endpoint})
			if err != nil {
				t.Fatal(err)
			}
			session := &stackSession{orchestrator: fakeOrchestrator}

			address, err := session.readTargetAddress()
			if err != nil {
				t.Fatal(err)
			}
			if address != test.expectedAddress {
				t.Errorf("expected %+v, got %+v", test.expectedAddress, address)
			}
		})
	}
}
