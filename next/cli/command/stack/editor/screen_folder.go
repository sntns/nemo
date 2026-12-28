package editor

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

type folderScreen struct {
	textField
	draft *draft
}

func newFolderScreen(d *draft) *folderScreen {
	folder, isFolder := parseFolderRemote(d.manifest.Remote)
	if !isFolder {
		folder = getWorkingDirectory()
	}
	return &folderScreen{textField: newTextField(folder, "/media/kit"), draft: d}
}

func (s *folderScreen) Title() string { return "In which folder are the bundles?" }

func (s *folderScreen) Description() string {
	return "The bundle api is the OCI layout api.oci of this folder."
}

func (s *folderScreen) Save() error {
	_, isFolder := parseFolderRemote(s.draft.manifest.Remote)
	if isFolder && !s.isChanged() {
		return nil
	}
	if s.text() == "" {
		return errors.New("the folder is required")
	}
	if strings.Contains(s.text(), "{{") {
		return errors.New("expected the path of a folder")
	}
	folder := makeTypedPathAbsolute(os.ExpandEnv(s.text()))
	s.draft.manifest.Remote = folderPrefix + filepath.FromSlash(filepath.Clean(folder)+folderSuffix)
	return nil
}
