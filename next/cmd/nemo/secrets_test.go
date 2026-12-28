package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/sntns/nemo/next/pkg/contract"
	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/engine"
	"github.com/sntns/nemo/next/pkg/engine/enginetest"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/records"
	"github.com/sntns/nemo/next/pkg/records/file"
)

// The secret has characters that JSON escapes: its plain part must not leak
// either.
const (
	secret     = `s3cr3t<"tls">\key`
	secretPart = "s3cr3t"
)

// newSecretPrintingEnv returns an environment whose web installer prints its
// credential in a log, a service error, a warning and its exit message.
func newSecretPrintingEnv(t *testing.T) *testEnv {
	env := newTestEnv(t)
	env.clock = time.Now
	t.Setenv("SHOP_TLS_KEY", secret)
	serviceLine, err := json.Marshal(contract.ProgressLine{Kind: contract.LineKindService, ID: "shop_web", Status: "failed", Error: "refused " + secret})
	if err != nil {
		t.Fatal(err)
	}
	warningLine, err := json.Marshal(contract.ProgressLine{Kind: contract.LineKindWarning, Text: "weak " + secret})
	if err != nil {
		t.Fatal(err)
	}
	env.handleInstaller("web", func(_ context.Context, _ driver.Operation, events event.Sink) driver.Exit {
		for _, line := range []string{"the key is " + secret, string(serviceLine), string(warningLine)} {
			events.Emit(event.Event{Kind: event.Log, Text: line})
		}
		return driver.Exit{Code: 1, Message: "exited with " + secret}
	})
	return env
}

func assertJSONEvents(t *testing.T, stderr string) {
	t.Helper()
	for line := range strings.Lines(stderr) {
		var printedEvent event.Event
		err := json.Unmarshal([]byte(line), &printedEvent)
		if (err != nil || printedEvent.Kind == "" || printedEvent.Stack != "shop") && !strings.HasPrefix(line, "error: ") {
			t.Errorf("expected an event of shop, got %s", line)
		}
	}
}

func TestOutputHidesSecretsAndRecordsLocation(t *testing.T) {
	for _, progress := range []string{"", "json"} {
		t.Run("--progress "+progress, func(t *testing.T) {
			env := newSecretPrintingEnv(t)
			shopFile := env.writeFile("shop.yaml", shopYAML)
			assertHidden := func(expected string, args ...string) {
				t.Helper()
				result := env.runCommand(append(args, "-f", shopFile, "--progress", progress)...)
				assertContains(t, result.stderr, expected)
				assertNotContains(t, result.stdout+result.stderr, secretPart, env.home)
				if progress == "json" {
					assertJSONEvents(t, result.stderr)
				}
			}
			assertHidden("service", "up")
			assertHidden("web", "up")
			assertHidden("web: io.cnab.status", "installation", "invoke", "web", "io.cnab.status")

			recordsStore := file.New(filepath.Join(env.home, "shop", "records"))
			lockID, err := recordsStore.Lock(t.Context(), records.LockInfo{
				ID:        "01JHOLDER",
				Operation: "up",
				Who:       "ana@mac",
				Created:   time.Now(),
			})
			if err != nil {
				t.Fatal(err)
			}
			assertHidden("the stack is locked by nemo up, run by ana@mac", "up", "--lock-timeout", "300ms")
			if err := recordsStore.Unlock(t.Context(), lockID); err != nil {
				t.Fatal(err)
			}
			assertHidden("uninstall", "down", "-v")
		})
	}
}

func TestUpInstallerFailureReason(t *testing.T) {
	env := newTestEnv(t)
	shopFile := env.writeFile("shop.yaml", shopYAML)

	// With a reason: it is printed live and at the end of the node, and recorded.
	env.handleInstaller("database", func(_ context.Context, _ driver.Operation, events event.Sink) driver.Exit {
		events.Emit(event.Event{Kind: event.Log, Text: "creating the cluster"})
		events.Emit(event.Event{Kind: event.Log, Text: `{"kind":"service","id":"shop_database","status":"failed","error":"No space left on device"}`})
		return driver.Exit{Code: 1, Message: "the installer exited with code 1"}
	})
	result := env.mustFail("error: shop: database: install failed: service shop_database: No space left on device; not run: api. ", "up", "-f", shopFile)
	assertContains(t, removeDurations(result.stderr), "database: service shop_database failed: No space left on device", "database: install failed: service shop_database: No space left on device\n")
	assertNotContains(t, result.stderr, "| creating the cluster", "exited with code 1")
	stackRecords, _, err := env.newEngine().GetRecords(t.Context(), engine.Stack{Name: "shop"})
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(stackRecords)
	if err != nil {
		t.Fatal(err)
	}
	assertContains(t, string(data)+readDirFiles(t, filepath.Join(env.home, "shop", "records")), "No space left on device")

	// Without a reason: the last lines of the installer are printed.
	env.handleInstaller("database", func(_ context.Context, _ driver.Operation, events event.Sink) driver.Exit {
		events.Emit(event.Event{Kind: event.Log, Text: "creating the cluster"})
		return driver.Exit{Code: 1, Message: "the installer exited with code 1"}
	})
	result = env.mustFail("error: shop: database: install failed: the installer exited with code 1; not run: api. ", "up", "-f", shopFile)
	assertContains(t, removeDurations(result.stderr), "database: install failed: the installer exited with code 1\n         | creating the cluster\n")
}

func removeDurations(output string) string {
	return regexp.MustCompile(` \([0-9hms]+\)`).ReplaceAllString(output, "")
}

func readDirFiles(t *testing.T, dir string) string {
	t.Helper()
	var content strings.Builder
	err := filepath.WalkDir(dir, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		content.Write(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return content.String()
}

// One sink may get the events of two stacks.
func TestUpConcurrentStacksEvents(t *testing.T) {
	env := newTestEnv(t)
	env.clock = time.Now
	recorder := &event.Recorder{}
	nemoEngine, err := engine.New(append(env.engineOptions(), engine.WithHome(env.home), engine.WithEvents(recorder))...)
	if err != nil {
		t.Fatal(err)
	}
	upErrors := make(chan error)
	for _, name := range []string{"shop", "other"} {
		stack := env.parseStack(strings.Replace(shopYAML, "name: shop", "name: "+name, 1))
		go func() {
			_, err := nemoEngine.Up(t.Context(), stack, engine.UpOptions{})
			upErrors <- err
		}()
	}
	for range 2 {
		if err := <-upErrors; err != nil {
			t.Fatal(err)
		}
	}
	if err := enginetest.CheckStream(recorder.Events()); err != nil {
		t.Error(err)
	}
}

func TestRecordsWriterVersion(t *testing.T) {
	env := newTestEnv(t)
	if result := env.runCommand("up", "-f", env.writeFile("shop.yaml", shopYAML)); result.failed {
		t.Fatal(result.stderr)
	}
	stackRecords, _, err := env.newEngine().GetRecords(t.Context(), engine.Stack{Name: "shop"})
	if err != nil {
		t.Fatal(err)
	}
	assertContains(t, stackRecords.Writer, ", nemo "+nemoVersion)
}

// A value that nemo cannot read may be the secret itself.
func TestUpInvalidCredentialSourceNotPrinted(t *testing.T) {
	env := newTestEnv(t)
	result := env.mustFail("web: credential tls-key: invalid value source: vault", "up", "-f", env.writeFile("shop.yaml", shopYAML), "--credential", "tls-key=vault:s3cr3t")
	assertNotContains(t, result.stdout+result.stderr, "s3cr3t")
}
