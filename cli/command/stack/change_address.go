package stack

import (
	"encoding/json"
	"strings"

	"github.com/sntns/nemo/pkg/engine"
	"github.com/sntns/nemo/pkg/errdefs"
)

// changeAddress returns the stack with another host or another context for its target. If both
// are empty, it returns the stack as it is.
func changeAddress(nemoEngine *engine.Engine, stack engine.Stack, host, contextName string) (engine.Stack, error) {
	if host == "" && contextName == "" {
		return stack, nil
	}
	changedManifest := *stack.Manifest
	changedManifest.Target.Host = host
	changedManifest.Target.Context = contextName
	// The socket of the manifest is that of its own host.
	changedManifest.Target.Socket = ""
	if socket, isSocket := strings.CutPrefix(host, "unix://"); isSocket {
		changedManifest.Target.Socket = socket
	}
	stack.Manifest = &changedManifest
	if contextName == "" {
		return stack, nil
	}

	if nemoEngine.IsDockerTarget(changedManifest.Target) {
		// A docker context has its own TLS files.
		changedManifest.Target.TLS = nil
		return stack, nil
	}
	// The context of another target is in the settings of its orchestrator.
	orchestratorName := changedManifest.Target.Orchestrator
	settings := map[string]json.RawMessage{}
	if len(changedManifest.Target.Settings[orchestratorName]) > 0 {
		if err := json.Unmarshal(changedManifest.Target.Settings[orchestratorName], &settings); err != nil {
			return engine.Stack{}, errdefs.NewInvalidFieldError("target."+orchestratorName, "%v", err)
		}
	}
	if settings == nil { // the block is there, with nothing in it
		settings = map[string]json.RawMessage{}
	}
	contextJSON, err := json.Marshal(contextName)
	if err != nil {
		return engine.Stack{}, err
	}
	settings["context"] = contextJSON
	settingsJSON, err := json.Marshal(settings)
	if err != nil {
		return engine.Stack{}, err
	}
	changedManifest.Target.Context = ""
	changedManifest.Target.Settings = map[string]json.RawMessage{orchestratorName: settingsJSON}
	return stack, nil
}
