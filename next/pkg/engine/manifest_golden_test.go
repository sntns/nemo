package engine

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/sntns/nemo/next/pkg/manifest"
)

var update = flag.Bool("update", false, "write the golden files")

// The manifest that people write, and its JSON that programs read, do not change by accident.
func TestManifestGoldenFiles(t *testing.T) {
	data, err := os.ReadFile("testdata/shop.yaml")
	if err != nil {
		t.Fatal(err)
	}
	shopManifest, err := manifest.Decode(data, "/stacks/shop")
	if err != nil {
		t.Fatal(err)
	}
	if err := shopManifest.Validate(); err != nil {
		t.Fatal(err)
	}

	encodedYAML, err := shopManifest.Encode()
	if err != nil {
		t.Fatal(err)
	}
	compareWithGolden(t, "testdata/shop.kept.yaml", encodedYAML)

	encodedJSON, err := json.MarshalIndent(shopManifest, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	compareWithGolden(t, "testdata/shop.json", append(encodedJSON, '\n'))
}

// compareWithGolden compares a document with a golden file, which has the paths of Unix. With
// -update, it writes the file first.
func compareWithGolden(t *testing.T, path string, got []byte) {
	t.Helper()
	if runtime.GOOS == "windows" {
		workingFolder, err := os.Getwd()
		if err != nil {
			t.Fatal(err)
		}
		separator := `\`
		if filepath.Ext(path) == ".json" {
			// JSON writes a backslash twice, and has others, such as that of \u0026.
			separator = `\\`
		}
		got = bytes.ReplaceAll(got, []byte(filepath.VolumeName(workingFolder)+separator), []byte("/"))
		got = bytes.ReplaceAll(got, []byte(separator), []byte("/"))
	}
	if *update {
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	expected, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, expected) {
		t.Errorf("%s: expected\n%s\ngot\n%s", path, expected, got)
	}
}
