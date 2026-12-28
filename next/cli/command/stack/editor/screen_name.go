package editor

import (
	"fmt"

	"github.com/sntns/nemo/next/pkg/manifest"
)

type nameScreen struct {
	textField
	draft *draft
}

func newNameScreen(d *draft) *nameScreen {
	return &nameScreen{textField: newTextField(d.manifest.Name, "shop"), draft: d}
}

func (s *nameScreen) Title() string { return "What is the name of the stack?" }

func (s *nameScreen) Description() string {
	return "Lowercase letters, digits, - and _. The services of the stack start with this name."
}

func (s *nameScreen) Save() error {
	stackName := s.text()
	if err := manifest.ValidateStackName(stackName); err != nil {
		return err
	}
	if stackName != s.draft.initialName && s.draft.isNameTaken(stackName) {
		return fmt.Errorf("stack %s already exists: choose another name, or change it with nemo stack edit %s", stackName, stackName)
	}
	s.draft.manifest.Name = stackName
	return nil
}
