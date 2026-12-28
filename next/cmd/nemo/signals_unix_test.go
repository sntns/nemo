//go:build unix

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"testing"
	"time"

	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/records"
)

func newHelperProcessAttributes() *syscall.SysProcAttr { return nil }

// interruptProcess does what Ctrl-C does.
func interruptProcess(process *os.Process) error { return process.Signal(syscall.SIGINT) }

func TestUpTerminate(t *testing.T) {
	env := newTestEnv(t)
	process, _ := env.startNemoProcess()
	if err := process.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	env.checkCanceledUp(process)
}

// A closed terminal ends nemo, and its installer goes on.
func TestUpHangup(t *testing.T) {
	env := newTestEnv(t)
	process, _ := env.startNemoProcess()
	if err := process.Process.Signal(syscall.SIGHUP); err != nil {
		t.Fatal(err)
	}
	if err := process.Wait(); err == nil || process.ProcessState.ExitCode() != -1 {
		t.Fatalf("expected the signal to end the process, got %v", err)
	}
	if lastRun := env.getLastRun("database"); lastRun.Status != records.Running {
		t.Fatalf("expected a running run, got %+v", lastRun)
	}
	data, err := os.ReadFile(filepath.Join(env.home, "database.json"))
	if err != nil {
		t.Fatal(err)
	}
	var run driver.RunObject
	if err := json.Unmarshal(data, &run); err != nil {
		t.Fatal(err)
	}

	// The next command waits for the installer that still runs.
	shopFile := env.writeFile("shop.yaml", shopYAML)
	env.driver.AddRunObject(run, driver.Exit{})
	env.mustFail("database: the installer is still running", "up", "-f", shopFile, "--lock-timeout", "0s")

	// Once it has exited, its result is read and the database not installed again.
	run.State = driver.StateExited
	run.EndedAt = time.Now()
	env.driver.AddRunObject(run, driver.Exit{Outputs: map[string][]byte{"url": []byte("postgres://shop_database:5432")}})
	env.mustRun("up", "-f", shopFile)
	actions := env.modifyingActions()
	if slices.Contains(actions, "install database") || !slices.Contains(actions, "install api") {
		t.Fatalf("expected the install of api and not of database, got %v", actions)
	}
}
