package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/records"
)

const helperHomeEnv = "NEMO_TEST_HOME"

// writeRunObject writes the run of an operation, for the parent test to read.
func writeRunObject(path string, op driver.Operation) error {
	data, err := json.Marshal(driver.RunObject{
		RunReference: op.RunReference,
		Action:       op.Action,
		Modifies:     op.Modifies,
		State:        driver.StateRunning,
		CreatedAt:    time.Now(),
	})
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}

// TestUpHelperProcess is the nemo up that startNemoProcess runs in a process of
// its own.
func TestUpHelperProcess(t *testing.T) {
	home := os.Getenv(helperHomeEnv)
	if home == "" {
		t.Skip("run by the tests below")
	}
	env := newTestEnv(t)
	env.home = home
	env.handleInstaller("database", func(ctx context.Context, op driver.Operation, events event.Sink) driver.Exit {
		if err := writeRunObject(filepath.Join(home, "database.json"), op); err != nil {
			return driver.Exit{Code: 1, Message: err.Error()}
		}
		for i := range 20 {
			events.Emit(event.Event{Kind: event.Log, Text: fmt.Sprintf(`{"kind":"log","text":"migrating %d"}`, i)})
			select {
			case <-ctx.Done():
				return driver.Exit{Code: 143}
			case <-time.After(20 * time.Millisecond):
			}
		}
		return driver.Exit{Outputs: map[string][]byte{"url": []byte("postgres://shop_database:5432")}}
	})
	args := []string{"up", "-f", env.writeFile("shop.yaml", shopYAML)}
	err := nemoMain(t.Context(), args, env.newCLIOptions(os.Stdout, os.Stderr, env.engineOptions())...)
	if err != nil {
		printCommandError(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(0)
}

// startNemoProcess starts nemo up in a process, and returns once its database is
// being installed, with the read end of its output.
func (env *testEnv) startNemoProcess() (*exec.Cmd, *os.File) {
	env.t.Helper()
	reader, writer, err := os.Pipe()
	if err != nil {
		env.t.Fatal(err)
	}
	env.t.Cleanup(func() { _ = reader.Close() })
	process := exec.Command(os.Args[0], "-test.run", "^TestUpHelperProcess$")
	process.Env = append(os.Environ(), helperHomeEnv+"="+env.home)
	process.SysProcAttr = newHelperProcessAttributes()
	process.Stdout = writer
	process.Stderr = writer
	err = process.Start()
	_ = writer.Close()
	if err != nil {
		env.t.Fatal(err)
	}
	var output strings.Builder
	for scanner := bufio.NewScanner(reader); scanner.Scan(); {
		output.WriteString(scanner.Text() + "\n")
		if strings.Contains(scanner.Text(), "migrating") {
			return process, reader
		}
	}
	env.t.Fatalf("expected the install of the database, the process ended (%v):\n%s", process.Wait(), output.String())
	return nil, nil
}

func (env *testEnv) getLastRun(installation string) records.Run {
	env.t.Helper()
	stackRecords, _, err := env.newEngine().GetRecords(env.t.Context(), env.parseStack(shopYAML))
	if err != nil || stackRecords == nil {
		env.t.Fatal(stackRecords, err)
	}
	return stackRecords.Installations[installation].LastRun()
}

// The case of "nemo up 2>&1 | head -5": the up goes on to its end.
func TestUpClosedPipe(t *testing.T) {
	env := newTestEnv(t)
	process, pipe := env.startNemoProcess()
	if err := pipe.Close(); err != nil {
		t.Fatal(err)
	}
	if err := process.Wait(); err != nil {
		t.Fatalf("expected success, got %v, the database %+v", err, env.getLastRun("database"))
	}
	for _, installation := range []string{"database", "api", "web"} {
		if lastRun := env.getLastRun(installation); lastRun.Status != records.Succeeded {
			t.Errorf("%s: expected a success, got %+v", installation, lastRun)
		}
	}
}

func TestUpInterrupt(t *testing.T) {
	env := newTestEnv(t)
	process, _ := env.startNemoProcess()
	if err := interruptProcess(process.Process); err != nil {
		t.Fatal(err)
	}
	env.checkCanceledUp(process)
}

func (env *testEnv) checkCanceledUp(process *exec.Cmd) {
	env.t.Helper()
	if err := process.Wait(); process.ProcessState.ExitCode() != 1 {
		env.t.Errorf("expected exit code 1, got %v", err)
	}
	if lastRun := env.getLastRun("database"); lastRun.Status != records.Canceled {
		env.t.Errorf("expected a canceled run, got %+v", lastRun)
	}
}
