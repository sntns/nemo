package editor

import (
	"errors"
	"maps"
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/sntns/nemo/next/cli/command/formatter"
)

// layoutsScreen asks which bundles of a folder to install.
type layoutsScreen struct {
	draft  *draft
	folder string
	cursor int
	// selected has the names of the bundles to install.
	selected map[string]bool
}

func newLayoutsScreen(d *draft) *layoutsScreen {
	folder, _ := parseFolderRemote(d.manifest.Remote)
	selected := map[string]bool{}
	for _, installationName := range d.listRemoteInstallations() {
		selected[installationName] = true
	}
	return &layoutsScreen{draft: d, folder: folder, selected: selected}
}

func (s *layoutsScreen) Title() string { return "Which bundles does the stack install?" }

func (s *layoutsScreen) Description() string { return "The bundles of " + s.folder + "." }

func (s *layoutsScreen) Keys() string { return "↑/↓ move · space choose" }

func (s *layoutsScreen) HandleKey(key tea.KeyPressMsg) bool {
	bundleNames := s.listBundleNames()
	switch key.String() {
	case "up", "k":
		s.cursor = max(0, s.cursor-1)
	case "down", "j":
		s.cursor = max(0, min(len(bundleNames)-1, s.cursor+1))
	case "space":
		if s.cursor < len(bundleNames) {
			bundleName := bundleNames[s.cursor]
			s.selected[bundleName] = !s.selected[bundleName]
		}
	case "enter":
		return true
	}
	return false
}

func (s *layoutsScreen) HandlePaste(string) error { return nil }

// listBundleNames returns the bundles of the folder, and the installations of the manifest
// whose bundle is not there.
func (s *layoutsScreen) listBundleNames() []string {
	bundleNames := slices.Collect(maps.Keys(s.draft.reader.folders[s.folder].bundles))
	for _, installationName := range s.draft.listRemoteInstallations() {
		if !slices.Contains(bundleNames, installationName) {
			bundleNames = append(bundleNames, installationName)
		}
	}
	slices.Sort(bundleNames)
	return bundleNames
}

func (s *layoutsScreen) View(int) ([]string, int) {
	folderRead := s.draft.reader.folders[s.folder]
	if folderRead.isReading {
		return []string{formatReading("the bundles of " + s.folder)}, 0
	}

	var lines []string
	if folderRead.err != nil {
		lines = append(lines, "   "+formatter.Red.Render(removeControlCharacters(folderRead.err.Error())))
	}
	cursorLine := 0
	for i, bundleName := range s.listBundleNames() {
		checkbox := "[ ]"
		if s.selected[bundleName] {
			checkbox = "[" + formatter.Green.Render("x") + "]"
		}
		detail := formatter.Red.Render("not in the folder")
		if bundleInfo := folderRead.bundles[bundleName]; bundleInfo != nil {
			detail = formatter.Faint.Render(bundleInfo.Version)
		}
		if i == s.cursor {
			cursorLine = len(lines)
		}
		lines = append(lines, formatCursor(i == s.cursor)+checkbox+" "+removeControlCharacters(bundleName)+" "+detail)
	}
	return lines, cursorLine
}

func (s *layoutsScreen) Save() error {
	folderRead := s.draft.reader.folders[s.folder]
	if folderRead.isReading {
		return errors.New("nemo is still reading the folder")
	}
	var installationNames []string
	for _, bundleName := range s.listBundleNames() {
		if s.selected[bundleName] {
			installationNames = append(installationNames, bundleName)
		}
	}
	hasOtherInstallations := len(s.draft.manifest.Installations) > len(s.draft.listRemoteInstallations())
	if len(installationNames) == 0 && !hasOtherInstallations {
		return errors.New("choose at least one bundle, with the space bar")
	}

	if err := s.draft.checkDependencies(installationNames); err != nil {
		return err
	}
	s.draft.setRemoteInstallations(installationNames)
	// A layout has one version of its bundle.
	for _, installationName := range installationNames {
		if bundleInfo := folderRead.bundles[installationName]; bundleInfo != nil {
			s.draft.setVersion(installationName, bundleInfo.Version)
		}
	}
	return nil
}
