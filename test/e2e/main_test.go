//go:build e2e

// Package e2e runs nemo as a person does: the program and the image of gill, as a release
// has them, on a Docker of their own. make e2e builds both.
package e2e

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/sntns/nemo/internal/testutil/daemon"
)

const busyboxImage = "busybox:1.37"

// programFolder has nemo.
var programFolder string

func TestMain(m *testing.M) {
	os.Exit(runTests(m))
}

func runTests(m *testing.M) int {
	programFolder = os.Getenv("NEMO_TEST_PROGRAMS")
	if programFolder == "" || os.Getenv("NEMO_INSTALLER") == "" {
		fmt.Fprintln(os.Stderr, "run these tests with make e2e, which builds nemo and gill")
		return 1
	}
	testDaemon, err := daemon.Start(context.Background(), daemon.Options{Images: []string{busyboxImage}})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer func() {
		if err := testDaemon.Stop(); err != nil {
			fmt.Fprintln(os.Stderr, err)
		}
	}()
	if err := testDaemon.SetEnvironment(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return m.Run()
}

// person is somebody at a terminal, with a home of their own.
type person struct {
	t      *testing.T
	folder string
	home   string
	// commandFolder has the curl of the test.
	commandFolder string
}

func newPerson(t *testing.T) *person {
	t.Helper()
	user := &person{
		t:             t,
		folder:        t.TempDir(),
		home:          t.TempDir(),
		commandFolder: t.TempDir(),
	}
	// The ports are published on the Docker of the tests, not on this machine.
	curlScript := "#!/bin/sh\nexec docker run --rm --network host " + busyboxImage + " wget -q -O - \"$1\"\n"
	if err := os.WriteFile(filepath.Join(user.commandFolder, "curl"), []byte(curlScript), 0o755); err != nil {
		t.Fatal(err)
	}
	return user
}

// runScript runs commands in a shell that stops at the first error, and returns what they
// print on stdout.
func (user *person) runScript(script string) string {
	user.t.Helper()
	command := exec.CommandContext(user.t.Context(), "bash", "-e", "-o", "pipefail", "-c", script)
	command.Dir = user.folder
	command.Env = append(os.Environ(),
		"PATH="+user.commandFolder+":"+programFolder+":"+os.Getenv("PATH"),
		"HOME="+user.home,
		"NEMO_HOME="+filepath.Join(user.home, ".nemo"),
		"DOCKER_CONFIG="+filepath.Join(user.home, ".docker"),
	)
	command.Stderr = user.t.Output()
	stdout, err := command.Output()
	user.t.Logf("%s", stdout)
	if err != nil {
		user.t.Fatalf("%v in the script:\n%s", err, script)
	}
	return string(stdout)
}
