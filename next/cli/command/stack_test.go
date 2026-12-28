package command

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/sntns/nemo/next/pkg/errdefs"
)

const shopManifest = `schemaVersion: 1
name: shop
target: {orchestrator: swarm}
installations: [{name: api, bundle: {repository: registry.example.com/shop/api, version: 1.4.0}}]
`

func TestGetStackWithManifest(t *testing.T) {
	home := t.TempDir()
	shopFile := writeManifest(t, home, "shop")
	writeManifest(t, home, "bank") // edited by hand: its name is still shop
	nemoCli := newTestCli(t, io.Discard, WithHome(home))

	tests := []struct {
		name          string
		opts          StackOptions
		expectedStack string
		expectedErr   error
	}{
		{
			name:          "by name",
			opts:          StackOptions{Name: "shop"},
			expectedStack: "shop",
		},
		{
			name:          "by file",
			opts:          StackOptions{File: shopFile},
			expectedStack: "shop",
		},
		{
			name:        "file and name",
			opts:        StackOptions{File: shopFile, Name: "bank"},
			expectedErr: errdefs.ErrInvalid,
		},
		{
			name:        "manifest of another stack",
			opts:        StackOptions{Name: "bank"},
			expectedErr: errdefs.ErrInvalid,
		},
		{
			name:        "no current stack",
			expectedErr: errdefs.ErrInvalid,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			stack, err := nemoCli.GetStackWithManifest(t.Context(), tc.opts)
			if !errors.Is(err, tc.expectedErr) {
				t.Fatalf("expected error %v, got %v", tc.expectedErr, err)
			}
			if err != nil {
				return
			}
			if stack.Manifest.Name != tc.expectedStack {
				t.Errorf("expected stack %s, got %s", tc.expectedStack, stack.Manifest.Name)
			}
		})
	}
}

func writeManifest(t *testing.T, home, stackName string) string {
	t.Helper()
	path := filepath.Join(home, stackName, "manifest.yaml")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(shopManifest), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func newTestCli(t *testing.T, out io.Writer, cliOpts ...CLIOption) *NemoCli {
	t.Helper()
	cliOpts = append([]CLIOption{
		WithOutputStream(out),
		WithErrorStream(out),
		WithHome(t.TempDir()),
	}, cliOpts...)
	nemoCli, err := NewNemoCli(cliOpts...)
	if err != nil {
		t.Fatal(err)
	}
	return nemoCli
}

func TestFormatFlagsOfFileWithSpaces(t *testing.T) {
	expected := " -f " + quoteForShell("my stacks/shop.yaml")
	if flags := (StackOptions{File: "my stacks/shop.yaml"}).FormatFlags(); flags != expected || flags == " -f my stacks/shop.yaml" {
		t.Errorf("expected %q, got %q", expected, flags)
	}
}
