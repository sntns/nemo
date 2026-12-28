package editor

import "errors"

type contextScreen struct {
	textField
	draft *draft
}

func newContextScreen(d *draft) *contextScreen {
	return &contextScreen{textField: newTextField(d.manifest.Target.Context, "production"), draft: d}
}

func (s *contextScreen) Title() string { return "What is the name of the docker context?" }

func (s *contextScreen) Description() string { return "docker context ls shows them." }

func (s *contextScreen) Save() error {
	if s.text() == "" {
		return errors.New("the name of the context is required")
	}
	s.draft.manifest.Target.Context = s.text()
	s.draft.manifest.Target.Host = ""
	return nil
}
