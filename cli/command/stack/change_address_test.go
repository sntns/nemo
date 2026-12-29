package stack

import (
	"testing"

	"github.com/sntns/nemo/pkg/builtins"
	"github.com/sntns/nemo/pkg/engine"
	"github.com/sntns/nemo/pkg/manifest"
)

func TestChangeAddress(t *testing.T) {
	nemoEngine, err := engine.New(engine.WithPlugins(builtins.Plugins()))
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name             string
		target           string
		host, context    string
		expectedTarget   manifest.Target
		expectedSettings string
	}{
		{
			name:           "a host, without the socket of the other",
			target:         "orchestrator: swarm\n  host: ssh://vm2\n  socket: /run/user/1000/docker.sock",
			host:           "ssh://vm1",
			expectedTarget: manifest.Target{Host: "ssh://vm1"},
		},
		{
			name:           "a socket",
			target:         "orchestrator: compose",
			host:           "unix:///run/user/1000/docker.sock",
			expectedTarget: manifest.Target{Host: "unix:///run/user/1000/docker.sock", Socket: "/run/user/1000/docker.sock"},
		},
		{
			name:           "a docker context",
			target:         "orchestrator: swarm\n  host: ssh://vm2",
			context:        "prod",
			expectedTarget: manifest.Target{Context: "prod"},
		},
		{
			name:             "a context of kubectl",
			target:           "orchestrator: kubernetes\n  kubernetes:\n    context: staging",
			context:          "prod",
			expectedSettings: `{"context":"prod"}`,
		},
		{
			name:             "a context of kubectl, with an empty block",
			target:           "orchestrator: kubernetes\n  kubernetes:",
			context:          "prod",
			expectedSettings: `{"context":"prod"}`,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			stackManifest, err := manifest.Decode([]byte("schemaVersion: 1\nname: shop\ntarget:\n  "+test.target+"\n"), "")
			if err != nil {
				t.Fatal(err)
			}
			formerHost := stackManifest.Target.Host

			changedStack, err := changeAddress(nemoEngine, engine.Stack{Manifest: stackManifest}, test.host, test.context)
			if err != nil {
				t.Fatal(err)
			}
			changedTarget := changedStack.Manifest.Target
			if changedTarget.Host != test.expectedTarget.Host || changedTarget.Context != test.expectedTarget.Context || changedTarget.Socket != test.expectedTarget.Socket {
				t.Errorf("expected %+v, got %+v", test.expectedTarget, changedTarget)
			}
			if settings := string(changedTarget.Settings["kubernetes"]); settings != test.expectedSettings {
				t.Errorf("expected the settings %q, got %q", test.expectedSettings, settings)
			}
			if stackManifest.Target.Host != formerHost {
				t.Error("expected the manifest of the stack unchanged")
			}
		})
	}
}
