package editor

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/sntns/nemo/next/pkg/manifest"
)

// remoteScreen asks for the template of the address of the bundles.
type remoteScreen struct {
	textField
	draft *draft
}

func newRemoteScreen(d *draft) *remoteScreen {
	return &remoteScreen{
		textField: newTextField(d.manifest.Remote, "docker://registry.example.com/{{.Component}}/bundle:{{.Version}}"),
		draft:     d,
	}
}

func (s *remoteScreen) Title() string { return "What is the address of the bundles?" }

func (s *remoteScreen) Description() string {
	return "{{.Component}} is the name of a bundle, and {{.Version}} its version. It starts with docker:// for a registry, or with oci: for OCI layouts."
}

func (s *remoteScreen) Save() error {
	if s.text() != "" && !s.isChanged() {
		return nil
	}
	if s.text() == "" {
		return errors.New("the address is required")
	}
	hasKnownStart := strings.HasPrefix(s.text(), registryPrefix) || strings.HasPrefix(s.text(), folderPrefix) || filepath.IsAbs(s.text())
	if !hasKnownStart {
		return errors.New("expected docker:// or oci: at the start of the address")
	}
	remote := manifest.MakeAddressAbsolute(s.text(), getWorkingDirectory())

	exampleManifest := manifest.Manifest{Remote: remote}
	exampleAddress, err := exampleManifest.BundleAddress(manifest.Installation{
		Name:   "api",
		Bundle: manifest.BundleRef{Version: "1.4.0"},
	})
	if err != nil {
		return err
	}
	if _, err := manifest.ParseAddress(exampleAddress); err != nil {
		return fmt.Errorf("the address of the bundle api 1.4.0 would be %w", err)
	}
	s.draft.manifest.Remote = remote
	return nil
}
