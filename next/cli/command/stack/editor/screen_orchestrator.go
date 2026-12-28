package editor

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
)

type orchestratorScreen struct {
	choiceField
	draft *draft
}

// orchestratorHelps tells what the orchestrators of nemo do. Another one only has its name.
var orchestratorHelps = map[string]string{
	"compose":      "containers on one Docker, as docker compose runs them",
	"swarm":        "services on a Swarm cluster",
	kubernetesName: "a cluster, for the bundles of other tools such as Porter",
}

func newOrchestratorScreen(d *draft) *orchestratorScreen {
	var options []option
	for _, orchestratorName := range d.engine.ListOrchestrators() {
		options = append(options, option{value: orchestratorName, label: orchestratorName, help: orchestratorHelps[orchestratorName]})
	}
	currentName := d.manifest.Target.Orchestrator
	if currentName != "" && !slices.Contains(d.engine.ListOrchestrators(), currentName) {
		options = append(options, option{value: currentName, label: currentName, help: "of the manifest, which this nemo does not know"})
	}
	options = append(options, option{value: "", label: "none", help: "the bundles know themselves where they install"})

	screen := &orchestratorScreen{choiceField: newChoiceField(options, currentName), draft: d}
	if !d.isOrchestratorChosen {
		screen.cursor = 0
	}
	return screen
}

func (s *orchestratorScreen) Title() string { return "What runs the services of the stack?" }

func (s *orchestratorScreen) Description() string {
	settingNames := slices.Sorted(maps.Keys(s.draft.manifest.Target.Settings))
	if len(settingNames) == 0 {
		return ""
	}
	return "The manifest has settings for " + strings.Join(settingNames, ", ") + ". Another choice removes them."
}

func (s *orchestratorScreen) Save() error {
	s.draft.isOrchestratorChosen = true
	orchestratorName := s.selectedValue()
	if orchestratorName == s.draft.manifest.Target.Orchestrator {
		return nil
	}
	s.draft.manifest.Target.Orchestrator = orchestratorName
	settings, hasSettings := s.draft.manifest.Target.Settings[orchestratorName]
	s.draft.manifest.Target.Settings = nil
	if hasSettings {
		s.draft.manifest.Target.Settings = map[string]json.RawMessage{orchestratorName: settings}
	}
	if s.draft.refusesDockerAddress() {
		s.draft.manifest.Target.Host = ""
		s.draft.manifest.Target.Context = ""
		s.draft.dockerSource = dockerOfEnvironment
	}
	if !s.draft.engine.IsDockerTarget(s.draft.manifest.Target) {
		s.draft.manifest.Target.Images = ""
	}
	return nil
}
