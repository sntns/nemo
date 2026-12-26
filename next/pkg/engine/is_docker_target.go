package engine

import (
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/manifest"
	"github.com/sntns/nemo/next/pkg/plugin"
)

// IsDockerTarget returns true if the target of a manifest is a Docker engine. It connects
// to nothing. The Terraform provider calls it to know whether the Docker host of its
// provider block is for this target.
func (e *Engine) IsDockerTarget(target manifest.Target) bool {
	openedOrchestrator, err := e.plugins.Orchestrators.Open("orchestrator", target.Orchestrator, plugin.Config{
		Settings:   plugin.Settings{JSON: target.Settings[target.Orchestrator]},
		ValueStore: e.plugins.ValueStore,
		Keychain:   e.plugins.Keychain,
		Events:     event.Discard,
	})
	if err != nil {
		return false // the command that opens it says why
	}
	defer openedOrchestrator.Close() //nolint:errcheck // nothing was connected
	return openedOrchestrator.Capabilities().HasDocker
}
