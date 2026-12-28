package manifest

import (
	"fmt"
	"os"
	"path/filepath"
)

// Load reads the manifest of a file, and validates it.
func Load(path string) (*Manifest, error) {
	manifest, err := LoadWithoutValidation(path)
	if err != nil {
		return nil, err
	}
	if err := manifest.Validate(); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return manifest, nil
}

// LoadWithoutValidation reads the manifest of a file that may not be complete, for a caller
// that completes it and calls Validate.
func LoadWithoutValidation(path string) (*Manifest, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	baseDirectory, err := filepath.Abs(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	manifest, err := Decode(data, baseDirectory)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	manifest.File = filepath.Base(path)
	return manifest, nil
}
