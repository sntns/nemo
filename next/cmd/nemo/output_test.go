package main

import (
	"bytes"
	"os"
	"strings"
	"syscall"
	"testing"
)

func TestOutputWriteError(t *testing.T) {
	env := newTestEnv(t)
	var stderr bytes.Buffer
	args := []string{"up", "--dry-run", "-f", env.writeFile("shop.yaml", shopYAML)}
	if exitCode := env.executeNemo(t.Context(), fullDiskWriter{}, &stderr, args, env.engineOptions()); exitCode == 0 {
		t.Error("expected a failure, got exit code 0")
	}
	assertContains(t, stderr.String(), "error: no space left on device")
}

// The case of "nemo status | head -1": no error is printed.
func TestOutputBrokenPipe(t *testing.T) {
	env := newTestEnv(t)
	shopFile := env.writeFile("shop.yaml", shopYAML)
	env.mustRun("up", "-f", shopFile)
	for _, verb := range [][]string{
		{"status"},
		{"up", "--dry-run"},
		{"logs", "web"},
	} {
		t.Run(strings.Join(verb, " "), func(t *testing.T) {
			var stderr bytes.Buffer
			args := append(verb, "-f", shopFile)
			exitCode := env.executeNemo(t.Context(), brokenPipeWriter{}, &stderr, args, env.engineOptions())
			if exitCode == 0 || strings.Contains(stderr.String(), "broken pipe") {
				t.Errorf("expected a silent failure, got exit code %d and %s", exitCode, stderr.String())
			}
		})
	}
}

type brokenPipeWriter struct{}

func (brokenPipeWriter) Write([]byte) (int, error) {
	return 0, &os.PathError{Op: "write", Path: "/dev/stdout", Err: syscall.EPIPE}
}

type fullDiskWriter struct{}

func (fullDiskWriter) Write([]byte) (int, error) { return 0, syscall.ENOSPC }
