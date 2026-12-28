//go:build unix

package file_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/sntns/nemo/next/pkg/records"
	"github.com/sntns/nemo/next/pkg/records/file"
)

// The document has the outputs in clear.
func TestPermissions(t *testing.T) {
	folder := filepath.Join(t.TempDir(), "shop")
	recordsStore := file.New(folder)
	if _, err := recordsStore.Lock(t.Context(), records.LockInfo{ID: "1"}); err != nil {
		t.Fatal(err)
	}
	if err := recordsStore.Put(t.Context(), []byte("{}")); err != nil {
		t.Fatal(err)
	}

	expectedModes := map[string]os.FileMode{
		folder:                                   0o700,
		filepath.Join(folder, "stack.json"):      0o600,
		filepath.Join(folder, "stack.json.lock"): 0o600,
	}
	for path, expectedMode := range expectedModes {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != expectedMode {
			t.Errorf("%s: expected mode %v, got %v", path, expectedMode, info.Mode().Perm())
		}
	}
}

func TestPutInReadOnlyFolder(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root can write in a read-only folder")
	}
	folder := t.TempDir()
	recordsStore := file.New(folder)
	if err := recordsStore.Put(t.Context(), []byte("one")); err != nil {
		t.Fatal(err)
	}

	if err := os.Chmod(folder, 0o500); err != nil {
		t.Fatal(err)
	}
	putError := recordsStore.Put(t.Context(), []byte("two"))
	if err := os.Chmod(folder, 0o700); err != nil {
		t.Fatal(err)
	}

	if putError == nil {
		t.Error("expected an error")
	}
	assertOnlyDocument(t, folder, "one")
}
