//go:build unix

package main

import (
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

func TestHomePermissions(t *testing.T) {
	env := newTestEnv(t)
	env.mustRun("stack", "import", env.writeFile("shop.yaml", shopYAML))
	env.mustRun("up")
	// The stored manifest and the records may hold secrets.
	err := filepath.WalkDir(env.home, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if mode := info.Mode().Perm(); mode&0o077 != 0 {
			t.Errorf("%s: expected a mode for the user only, got %v", strings.TrimPrefix(path, env.dir), mode)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
