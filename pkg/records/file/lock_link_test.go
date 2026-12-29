package file_test

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/sntns/nemo/pkg/records"
	"github.com/sntns/nemo/pkg/records/file"
)

// The lock file is emptied, then written: a link to another file would destroy it.
func TestLockFileIsLink(t *testing.T) {
	folder := t.TempDir()
	linkedPath := filepath.Join(t.TempDir(), "notes.txt")
	if err := os.WriteFile(linkedPath, []byte("notes"), 0o600); err != nil {
		t.Fatal(err)
	}
	lockPath := filepath.Join(folder, "stack.json.lock")
	if err := os.Symlink(linkedPath, lockPath); err != nil {
		if runtime.GOOS == "windows" {
			t.Skip("this account may not create a symbolic link: ", err)
		}
		t.Fatal(err)
	}

	_, err := file.New(folder).Lock(t.Context(), records.LockInfo{ID: "1"})
	if err == nil || !strings.Contains(err.Error(), lockPath+" is a symbolic link") {
		t.Errorf("expected an error that names the link, got %v", err)
	}
	linkedContent, err := os.ReadFile(linkedPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(linkedContent) != "notes" {
		t.Errorf("expected the linked file unchanged, got %q", linkedContent)
	}
}
