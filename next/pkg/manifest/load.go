package manifest

import (
	"fmt"
	"os"
	"path/filepath"
)

// Load reads the manifest of a file, and validates it.
func Load(path string) (*Manifest, error) {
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
	if err := manifest.Validate(); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return manifest, nil
}
