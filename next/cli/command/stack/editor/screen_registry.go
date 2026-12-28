package editor

import (
	"errors"
	"strings"

	"github.com/sntns/nemo/next/pkg/manifest"
)

type registryScreen struct {
	textField
	draft *draft
}

func newRegistryScreen(d *draft) *registryScreen {
	registry, _ := parseRegistryRemote(d.manifest.Remote)
	return &registryScreen{textField: newTextField(registry, "registry.example.com/shop"), draft: d}
}

func (s *registryScreen) Title() string { return "In which registry are the bundles?" }

func (s *registryScreen) Description() string {
	return "With registry.example.com/shop, the bundle api 1.4.0 is registry.example.com/shop/api:1.4.0."
}

func (s *registryScreen) Save() error {
	if s.text() != "" && !s.isChanged() {
		return nil
	}
	registry := strings.TrimSuffix(strings.TrimPrefix(s.text(), registryPrefix), "/")
	if registry == "" {
		return errors.New("the registry is required")
	}
	exampleAddress, err := manifest.ParseAddress(registryPrefix + registry + "/api:1.4.0")
	if err != nil {
		return errors.New("expected a registry and a folder in lowercase, such as registry.example.com/shop, without a version")
	}
	if exampleAddress.Tag != "1.4.0" {
		return errors.New("expected a registry and a folder, without a version")
	}
	s.draft.manifest.Remote = registryPrefix + registry + registrySuffix
	return nil
}
