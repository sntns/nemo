package editor

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/sntns/nemo/next/pkg/manifest"
)

// bundleNamesScreen asks for the names of the bundles, because a registry does not list its
// repositories.
type bundleNamesScreen struct {
	textField
	draft *draft
}

func newBundleNamesScreen(d *draft) *bundleNamesScreen {
	installationNames := strings.Join(d.listRemoteInstallations(), " ")
	return &bundleNamesScreen{textField: newTextField(installationNames, "database api web"), draft: d}
}

func (s *bundleNamesScreen) Title() string { return "Which bundles does the stack install?" }

func (s *bundleNamesScreen) Description() string {
	return "Their names, with a space between them. Each one becomes an installation of the stack."
}

func (s *bundleNamesScreen) Save() error {
	installationNames := strings.FieldsFunc(s.text(), func(r rune) bool { return r == ' ' || r == ',' })
	hasOtherInstallations := len(s.draft.manifest.Installations) > len(s.draft.listRemoteInstallations())
	if len(installationNames) == 0 && !hasOtherInstallations {
		return errors.New("give at least one bundle")
	}
	for i, installationName := range installationNames {
		if err := manifest.ValidateInstallationName(installationName); err != nil {
			return err
		}
		if slices.Contains(installationNames[:i], installationName) {
			return fmt.Errorf("%s is given twice", installationName)
		}
		installation, isListed := s.draft.manifest.FindInstallation(installationName)
		if isListed && !isAtRemote(installation) {
			return fmt.Errorf("the stack already has an installation %s, whose bundle is elsewhere", installationName)
		}
	}
	if err := s.draft.checkDependencies(installationNames); err != nil {
		return err
	}
	s.draft.setRemoteInstallations(installationNames)
	return nil
}
