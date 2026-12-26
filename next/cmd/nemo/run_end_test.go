package main

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/sntns/nemo/next/internal/runner"
	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/event"
)

// Every field of the end of a run must be printed or recorded: one that is
// neither has no reader.
func TestRunEndFields(t *testing.T) {
	tests := map[string]struct {
		log  string
		exit driver.Exit
		// missingImage removes the installer's image.
		missingImage bool
		// expectedStderr is printed by nemo up, expectedRecords is in the records.
		expectedStderr  string
		expectedRecords string
	}{
		"Code": {
			exit:           driver.Exit{Code: 3},
			expectedStderr: "database: upgrade failed",
		},
		"Message": {
			exit:            driver.Exit{Code: -1, Message: "the pod of the installer no longer exists"},
			expectedStderr:  "upgrade failed: the pod of the installer no longer exists",
			expectedRecords: `"message":"thepodoftheinstallernolongerexists"`,
		},
		"Outputs": {
			exit:            driver.Exit{Outputs: map[string][]byte{"url": []byte("postgres://x")}},
			expectedRecords: `"outputs":{"url":{"value":"postgres://x"`,
		},
		"LostOutputs": {
			exit:            driver.Exit{LostOutputs: []string{"url"}},
			expectedRecords: `"outputs":{"url":{"lostRunId":`,
		},
		"Status": {
			exit:            driver.Exit{Code: 3},
			expectedStderr:  "error: shop: database: upgrade failed",
			expectedRecords: `"status":"failed"`,
		},
		"Reason": {
			log:             `{"kind":"error","error":"no space left"}`,
			exit:            driver.Exit{Code: 1},
			expectedStderr:  "no space left",
			expectedRecords: "nospaceleft",
		},
		"Unchanged": {
			log:            progressLineUnchanged,
			expectedStderr: "database: unchanged",
		},
		"NeverStarted": {
			missingImage:    true,
			expectedStderr:  "the installer could not start: image registry.example.com/installers/database:1",
			expectedRecords: `"bundle":{"address":"docker://registry.example.com/shop/database:16.2.0"`,
		},
	}
	for _, field := range reflect.VisibleFields(reflect.TypeFor[runner.Result]()) {
		if field.Anonymous {
			continue
		}
		t.Run(field.Name, func(t *testing.T) {
			tc := tests[field.Name]
			if tc.expectedStderr == "" && tc.expectedRecords == "" {
				t.Fatal("expected a case for this field")
			}
			// Each expectation must be absent from an upgrade that succeeds.
			defaultStderr, defaultRecords := upgradeDatabase(t, "", driver.Exit{}, false)
			stderr, stackRecords := upgradeDatabase(t, tc.log, tc.exit, tc.missingImage)
			if tc.expectedStderr != "" && (!strings.Contains(stderr, tc.expectedStderr) || strings.Contains(defaultStderr, tc.expectedStderr)) {
				t.Errorf("expected %q in this stderr only, got:\n%s", tc.expectedStderr, stderr)
			}
			if tc.expectedRecords != "" && (!strings.Contains(stackRecords, tc.expectedRecords) || strings.Contains(defaultRecords, tc.expectedRecords)) {
				t.Errorf("expected %q in these records only, got:\n%s", tc.expectedRecords, stackRecords)
			}
		})
	}
}

// upgradeDatabase installs database, then upgrades it with an installer that
// prints log and returns exit. It returns the stderr of the upgrade and the
// records without their spaces.
func upgradeDatabase(t *testing.T, log string, exit driver.Exit, missingImage bool) (string, string) {
	t.Helper()
	env := newTestEnv(t)
	env.pushBundle("docker://registry.example.com/shop/database", "16.3.0", map[string]any{
		"definitions": map[string]any{"text": map[string]any{"type": "string"}},
		"outputs":     map[string]any{"url": map[string]any{"definition": "text", "path": "/cnab/app/outputs/url"}},
	})
	env.handleInstaller("database", succeedInstaller)
	databaseOnly, _, _ := strings.Cut(shopYAML, "  - name: api")
	env.mustRun("up", "-f", env.writeFile("shop.yaml", databaseOnly))
	env.handleInstaller("database", func(_ context.Context, _ driver.Operation, events event.Sink) driver.Exit {
		events.Emit(event.Event{Kind: event.Log, Text: log})
		return exit
	})
	if missingImage {
		env.handleInstaller("database", nil)
	}
	upgraded := env.writeFile("shop.yaml", strings.Replace(databaseOnly, "16.2.0", "16.3.0", 1))
	stderr := env.runCommand("up", "-f", upgraded).stderr
	data, err := os.ReadFile(filepath.Join(env.home, "shop", "records", "stack.json"))
	if err != nil {
		t.Fatal(err)
	}
	return stderr, strings.Join(strings.Fields(string(data)), "")
}
