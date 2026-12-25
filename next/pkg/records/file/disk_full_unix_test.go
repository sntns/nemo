//go:build unix

package file_test

import (
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"testing"

	"github.com/sntns/nemo/next/pkg/records/file"
)

const diskFullFolderEnv = "NEMO_TEST_DISK_FULL_FOLDER"

// The test runs itself in a second process that cannot write a file larger than
// 4 KiB, as if the disk were full in the middle of the write.
func TestPutOnFullDisk(t *testing.T) {
	folder := t.TempDir()
	if err := file.New(folder).Put(t.Context(), []byte("one")); err != nil {
		t.Fatal(err)
	}

	putProcess := exec.Command(os.Args[0], "-test.run", "^TestPutOnFullDiskProcess$")
	putProcess.Env = append(os.Environ(), diskFullFolderEnv+"="+folder)
	output, err := putProcess.CombinedOutput()
	if err == nil || !strings.Contains(string(output), "put failed: ") {
		t.Fatalf("expected Put to fail in the other process, got %v: %s", err, output)
	}
	assertOnlyDocument(t, folder, "one")
}

// TestPutOnFullDiskProcess is the second process of TestPutOnFullDisk.
func TestPutOnFullDiskProcess(t *testing.T) {
	folder := os.Getenv(diskFullFolderEnv)
	if folder == "" {
		t.Skip("only runs as a process of TestPutOnFullDisk")
	}
	// Without this, the write kills the process instead of returning an error.
	signal.Ignore(syscall.SIGXFSZ)
	if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &syscall.Rlimit{Cur: 4096, Max: 4096}); err != nil {
		t.Fatal(err)
	}
	largeDocument := strings.Repeat("two", 4096)
	if err := file.New(folder).Put(t.Context(), []byte(largeDocument)); err != nil {
		t.Fatal("put failed: ", err)
	}
}
