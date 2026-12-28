// Package store stores the manifests of the stacks that are used by their name.
package store

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/manifest"
)

// Store stores the manifests of the stacks that were created or imported, and the
// name of the current stack. The manifest of a stack is in
// <home>/<stack>/manifest.yaml. A stack that is run from a file is not in the
// store.
type Store struct {
	home string
}

// New returns the store of a home.
func New(home string) *Store {
	return &Store{home: home}
}

// Load returns the manifest of a stack, or errdefs.ErrNotFound.
func (s *Store) Load(name string) (*manifest.Manifest, error) {
	stackManifest, err := s.LoadWithoutValidation(name)
	if err != nil {
		return nil, err
	}
	if err := stackManifest.Validate(); err != nil {
		return nil, fmt.Errorf("%s: %w", s.manifestPath(name), err)
	}
	return stackManifest, nil
}

// LoadWithoutValidation is Load for a caller that corrects the manifest.
func (s *Store) LoadWithoutValidation(name string) (*manifest.Manifest, error) {
	if err := manifest.ValidateStackName(name); err != nil {
		return nil, err
	}
	path := s.manifestPath(name)
	stackManifest, err := manifest.LoadWithoutValidation(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, errdefs.Errorf(errdefs.ErrNotFound, "no saved manifest for stack %s", name)
	}
	if err != nil {
		return nil, err
	}
	if stackManifest.Name != name {
		return nil, errdefs.Errorf(errdefs.ErrInvalid, "%s is the manifest of stack %s, not of stack %s", path, stackManifest.Name, name)
	}
	return stackManifest, nil
}

// Save validates and writes a manifest. It is written with absolute paths,
// because nemo then reads it from any folder.
func (s *Store) Save(stackManifest *manifest.Manifest) error {
	if err := stackManifest.Validate(); err != nil {
		return err
	}
	data, err := stackManifest.Encode()
	if err != nil {
		return err
	}
	return writeFile(s.manifestPath(stackManifest.Name), data)
}

// Update applies a change to the manifest as it is in the store now. Another
// command may have written it since the caller read it.
func (s *Store) Update(name string, update func(*manifest.Manifest)) error {
	stackManifest, err := s.Load(name)
	if err != nil {
		return err
	}
	update(stackManifest)
	return s.Save(stackManifest)
}

// Remove removes the manifest of a stack. If the stack is the current one, there
// is no current stack any more.
func (s *Store) Remove(name string) error {
	if err := os.Remove(s.manifestPath(name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	current, err := s.GetCurrent()
	if err != nil {
		return err
	}
	if current != name {
		return nil
	}
	return os.Remove(s.currentPath())
}

// List returns the sorted names of the stacks.
func (s *Store) List() ([]string, error) {
	paths, err := filepath.Glob(s.manifestPath("*"))
	if err != nil {
		return nil, err
	}
	var names []string
	for _, path := range paths {
		name := filepath.Base(filepath.Dir(path))
		if manifest.ValidateStackName(name) == nil {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names, nil
}

// GetCurrent returns the name of the current stack, or an empty string.
func (s *Store) GetCurrent() (string, error) {
	data, err := os.ReadFile(s.currentPath())
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(data)), nil
}

// SetCurrent makes a stack of the store the current one.
func (s *Store) SetCurrent(name string) error {
	if _, err := s.Load(name); err != nil {
		return err
	}
	return writeFile(s.currentPath(), []byte(name+"\n"))
}

func (s *Store) manifestPath(name string) string {
	return filepath.Join(s.home, name, "manifest.yaml")
}

func (s *Store) currentPath() string {
	return filepath.Join(s.home, "current")
}

func writeFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return replaceFile(path, data)
}
