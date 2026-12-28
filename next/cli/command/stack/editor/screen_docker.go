package editor

type dockerScreen struct {
	choiceField
	draft *draft
}

func newDockerScreen(d *draft) *dockerScreen {
	options := []option{
		{value: string(dockerOfEnvironment), label: "The one of the docker command", help: "DOCKER_HOST, or the current docker context"},
		{value: string(dockerAtHost), label: "At an address", help: "such as ssh://user@server"},
		{value: string(dockerInContext), label: "In a docker context", help: "one that docker context ls shows"},
	}
	return &dockerScreen{choiceField: newChoiceField(options, string(d.dockerSource)), draft: d}
}

// isDockerMissing is true if the person chose an address or a context, and did not give it.
// The manifest then has another Docker, or none.
func (d *draft) isDockerMissing() bool {
	return d.usesDocker() &&
		(d.dockerSource == dockerAtHost && d.manifest.Target.Host == "" ||
			d.dockerSource == dockerInContext && d.manifest.Target.Context == "")
}

func (s *dockerScreen) Title() string { return "Which Docker?" }

func (s *dockerScreen) Description() string {
	if !s.draft.engine.IsDockerTarget(s.draft.manifest.Target) {
		return "It runs the installers of the bundles."
	}
	return "The stack is deployed on it."
}

func (s *dockerScreen) Save() error {
	s.draft.dockerSource = dockerSource(s.selectedValue())
	if s.draft.dockerSource == dockerOfEnvironment {
		s.draft.manifest.Target.Host = ""
		s.draft.manifest.Target.Context = ""
	}
	return nil
}
