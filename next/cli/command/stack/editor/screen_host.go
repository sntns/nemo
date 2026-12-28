package editor

import (
	"errors"

	"github.com/docker/cli/opts"
)

type hostScreen struct {
	textField
	draft *draft
}

func newHostScreen(d *draft) *hostScreen {
	return &hostScreen{textField: newTextField(d.manifest.Target.Host, "ssh://user@server"), draft: d}
}

func (s *hostScreen) Title() string { return "What is the address of the Docker?" }

func (s *hostScreen) Description() string {
	return "ssh://user@server, tcp://server:2376 or unix:///var/run/docker.sock."
}

func (s *hostScreen) Save() error {
	if s.text() != "" && !s.isChanged() {
		s.draft.manifest.Target.Context = ""
		return nil
	}
	if s.text() == "" {
		return errors.New("the address is required")
	}
	hasTLS := s.draft.manifest.Target.TLS != nil
	host, err := opts.ParseHost(hasTLS, s.text())
	if err != nil {
		return errors.New("expected an address that starts with ssh://, tcp:// or unix://")
	}
	s.draft.manifest.Target.Host = host
	s.draft.manifest.Target.Context = ""
	return nil
}
