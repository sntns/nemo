package file_test

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/records"
	"github.com/sntns/nemo/next/pkg/records/file"
	"github.com/sntns/nemo/next/pkg/records/recordstest"
)

func TestStore(t *testing.T) {
	recordstest.RunStoreSuite(t, func(t *testing.T) func() records.Store {
		folder := filepath.Join(t.TempDir(), "shop")
		return func() records.Store { return file.New(folder) }
	})
}

// Another version of nemo looks for these files.
func TestFileNames(t *testing.T) {
	folder := t.TempDir()
	recordsStore := file.New(folder)
	if _, err := recordsStore.Lock(t.Context(), records.LockInfo{ID: "01B"}); err != nil {
		t.Fatal(err)
	}
	if err := recordsStore.Put(t.Context(), []byte("{}")); err != nil {
		t.Fatal(err)
	}

	entries, err := os.ReadDir(folder)
	if err != nil {
		t.Fatal(err)
	}
	fileNames := []string{}
	for _, entry := range entries {
		fileNames = append(fileNames, entry.Name())
	}
	if expected := []string{"stack.json", "stack.json.lock"}; !slices.Equal(fileNames, expected) {
		t.Errorf("expected %q, got %q", expected, fileNames)
	}

	lockContent, err := os.ReadFile(filepath.Join(folder, "stack.json.lock"))
	if err != nil {
		t.Fatal(err)
	}
	if expected := `{"id":"01B","operation":"","who":"","version":"","created":"0001-01-01T00:00:00Z"}`; string(lockContent) != expected {
		t.Errorf("expected %s, got %s", expected, lockContent)
	}
	if err := recordsStore.Unlock(t.Context(), "01B"); err != nil {
		t.Fatal(err)
	}
}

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

// assertOnlyDocument checks that the folder has this document and nothing else,
// such as a temporary file.
func assertOnlyDocument(t *testing.T, folder, expectedDocument string) {
	t.Helper()
	document, err := file.New(folder).Get(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if string(document) != expectedDocument {
		t.Errorf("expected the document %q, got %q", expectedDocument, document)
	}
	entries, err := os.ReadDir(folder)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Errorf("expected only the document in the folder, got %v", entries)
	}
}

func TestListStacks(t *testing.T) {
	folder := t.TempDir()
	if err := file.New(filepath.Join(folder, "shop")).Put(t.Context(), []byte("{}")); err != nil {
		t.Fatal(err)
	}
	linkedFolder := t.TempDir()
	if err := file.New(linkedFolder).Put(t.Context(), []byte("{}")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(linkedFolder, filepath.Join(folder, "store")); err != nil {
		t.Fatal(err)
	}
	// None of these is a stack.
	if err := os.WriteFile(filepath.Join(folder, "notes.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(folder, "empty"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(folder, "nowhere"), filepath.Join(folder, "broken")); err != nil {
		t.Fatal(err)
	}

	stackNames, err := file.New(folder).ListStacks(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(stackNames, []string{"shop", "store"}) {
		t.Errorf("expected shop and store, got %v", stackNames)
	}

	t.Run("a stack that cannot be read", func(t *testing.T) {
		// A link to itself gives an error to root too, which a folder without
		// permission does not.
		if err := os.Mkdir(filepath.Join(folder, "bank"), 0o700); err != nil {
			t.Fatal(err)
		}
		documentPath := filepath.Join(folder, "bank", "stack.json")
		if err := os.Symlink(documentPath, documentPath); err != nil {
			t.Fatal(err)
		}
		stackNames, err := file.New(folder).ListStacks(t.Context())
		if err == nil {
			t.Errorf("expected an error, got %v", stackNames)
		}
	})
}

func TestDeleteError(t *testing.T) {
	folder := t.TempDir()
	// A folder that is not empty cannot be removed.
	if err := os.MkdirAll(filepath.Join(folder, "stack.json", "x"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := file.New(folder).Delete(t.Context()); err == nil {
		t.Error("expected an error")
	}
}

// A nemo that has just taken the lock has not written its LockInfo yet.
func TestLockWithoutInfo(t *testing.T) {
	folder := t.TempDir()
	if _, err := file.New(folder).Lock(t.Context(), records.LockInfo{ID: "1", Who: "ana@mac"}); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(filepath.Join(folder, "stack.json.lock"), 0); err != nil {
		t.Fatal(err)
	}

	_, err := file.New(folder).Lock(t.Context(), records.LockInfo{ID: "2"})
	var lockError *records.LockError
	if !errors.As(err, &lockError) {
		t.Fatalf("expected a LockError, got %v", err)
	}
	lockError.Stack = "shop"
	if expected := "stack shop is locked by another nemo, which could not be identified"; lockError.Error() != expected {
		t.Errorf("expected %q, got %q", expected, lockError.Error())
	}
}

func TestUnlockOfAnotherProcess(t *testing.T) {
	folder := t.TempDir()
	holder := file.New(folder)
	if _, err := holder.Lock(t.Context(), records.LockInfo{ID: "1"}); err != nil {
		t.Fatal(err)
	}
	if err := file.New(folder).Unlock(t.Context(), "1"); !errors.Is(err, errdefs.ErrNotFound) {
		t.Errorf("expected an ErrNotFound, got %v", err)
	}
	if err := holder.Unlock(t.Context(), "1"); err != nil {
		t.Error(err)
	}
}

// Windows refuses to replace a file that another program reads.
func TestPutWhileAnotherReads(t *testing.T) {
	folder := t.TempDir()
	recordsStore := file.New(folder)
	if err := recordsStore.Put(t.Context(), []byte("one")); err != nil {
		t.Fatal(err)
	}
	reader, err := os.Open(filepath.Join(folder, "stack.json"))
	if err != nil {
		t.Fatal(err)
	}
	time.AfterFunc(200*time.Millisecond, func() { reader.Close() })

	if err := recordsStore.Put(t.Context(), []byte("two")); err != nil {
		t.Fatal(err)
	}
	assertOnlyDocument(t, folder, "two")
}
