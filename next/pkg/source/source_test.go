package source_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/source"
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
