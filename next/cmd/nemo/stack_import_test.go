package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sntns/nemo/next/pkg/records"
	"github.com/sntns/nemo/next/pkg/records/s3"
)

// The saved manifest may be the only file with the place of the records.
func TestStackImportOverUnreadableManifest(t *testing.T) {
	env := newTestEnv(t)
	shopFile := env.writeFile("shop.yaml", shopYAML)
	env.mustRun("stack", "import", shopFile)
	savedManifestPath := filepath.Join(env.home, "shop", "manifest.yaml")
	const unreadableManifest = "records: s3://state/nemo\nname: [\n"
	if err := os.WriteFile(savedManifestPath, []byte(unreadableManifest), 0o600); err != nil {
		t.Fatal(err)
	}

	env.mustFail(savedManifestPath, "stack", "import", shopFile)
	savedManifest, err := os.ReadFile(savedManifestPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(savedManifest) != unreadableManifest {
		t.Errorf("expected the saved manifest unchanged, got:\n%s", savedManifest)
	}
}

// The lock may be on the records of the saved manifest, or on those of the imported one.
// The hint names the stack whose records are locked, and works as it is written.
func TestStackImportLocked(t *testing.T) {
	tests := []struct {
		name         string
		lockedPrefix string
		importFlags  []string
		expectedHint string
	}{
		{
			name:         "former records",
			lockedPrefix: "nemo/shop",
			expectedHint: "nemo stack unlock shop 01JKILLED",
		},
		{
			name:         "new records",
			lockedPrefix: "team/shop",
			expectedHint: "nemo stack unlock -f $FILE 01JKILLED",
		},
		{
			name:         "new records of another name",
			lockedPrefix: "team/shop",
			importFlags:  []string{"--name", "shop"},
			expectedHint: "nemo stack unlock shop 01JKILLED --records s3://state/team",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// Given a saved stack, and a lock that a killed nemo left
			env := newTestEnv(t)
			env.mustRun("stack", "import", env.writeFile("shop.yaml", bucketYAML))
			env.mustRun("up")
			recordsStore := s3.New(env.bucket, "state", tc.lockedPrefix)
			_, err := recordsStore.Lock(t.Context(), records.LockInfo{
				ID:        "01JKILLED",
				Operation: "up",
				Who:       "ci@runner-7",
			})
			if err != nil {
				t.Fatal(err)
			}
			teamYAML := strings.Replace(bucketYAML, "state/nemo", "state/team", 1)
			if len(tc.importFlags) > 0 {
				teamYAML = strings.Replace(teamYAML, "name: shop", "name: store", 1)
			}
			teamFile := env.writeFile("team.yaml", teamYAML)

			// When a manifest with other records is imported
			importArgs := append([]string{"stack", "import", teamFile, "--lock-timeout", "0s"}, tc.importFlags...)
			expectedHint := strings.Replace(tc.expectedHint, "$FILE", teamFile, 1)
			env.mustFail("remove the lock with: "+expectedHint+"\n", importArgs...)

			// Then the command of the hint removes the lock
			env.mustRun(strings.Fields(strings.TrimPrefix(expectedHint, "nemo "))...)
			env.mustRun(importArgs...)
		})
	}
}
