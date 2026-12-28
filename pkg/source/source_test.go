package source_test

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/sntns/nemo/pkg/errdefs"
	"github.com/sntns/nemo/pkg/source"
)

func TestHostStorePath(t *testing.T) {
	folder := t.TempDir()
	if err := os.WriteFile(filepath.Join(folder, "token"), []byte("t0ken"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SHOP_SECRETS", folder)
	t.Setenv("SHOP_NOTHING", "")
	if err := os.Unsetenv("SHOP_NOTHING"); err != nil {
		t.Fatal(err)
	}
	hostStore := &source.HostStore{}

	for _, path := range []string{filepath.Join(folder, "token"), "$SHOP_SECRETS/token", "${SHOP_SECRETS}/token"} {
		value, err := hostStore.Resolve("path", path)
		if err != nil || value != "t0ken" {
			t.Errorf("%s: expected the content of the file, got %q, %v", path, value, err)
		}
	}

	_, err := hostStore.Resolve("path", "$SHOP_NOTHING/token")
	if !errors.Is(err, errdefs.ErrNotFound) || err.Error() != "environment variable SHOP_NOTHING is not set, and the path of a file contains it" {
		t.Errorf("expected an error that names the variable, got %v", err)
	}
}

// A warning of the command must not end up in the password.
func TestHostStoreCommand(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the command is a script of sh")
	}
	folder := t.TempDir()
	for fileName, script := range map[string]string{
		"warn": "#!/bin/sh\necho 'the vault expires soon' >&2\nprintf '%s' \"$1\"\n",
		"fail": "#!/bin/sh\necho 'the vault is locked' >&2\nprintf 'half a s3cret'\nexit 3\n",
	} {
		if err := os.WriteFile(filepath.Join(folder, fileName), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	hostStore := &source.HostStore{}

	value, err := hostStore.Resolve("command", filepath.Join(folder, "warn")+" s3cret")
	if err != nil || value != "s3cret" {
		t.Errorf("expected what the command prints on stdout, got %q, %v", value, err)
	}

	value, err = hostStore.Resolve("command", filepath.Join(folder, "fail"))
	if err == nil || value != "" {
		t.Fatalf("expected an error and no value, got %q, %v", value, err)
	}
	if err.Error() != "exit status 3: the vault is locked" || strings.Contains(err.Error(), "s3cret") {
		t.Errorf("expected the reason that the command gives, got %q", err)
	}
}
