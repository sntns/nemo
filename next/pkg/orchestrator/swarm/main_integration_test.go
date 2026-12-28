//go:build integration

package swarm_test

import (
	"context"
	"fmt"
	"os"
	"testing"

	"github.com/sntns/nemo/next/internal/testutil/daemon"
)

// The tests of this package have a Swarm of two nodes: testDaemon is the manager.
var (
	testDaemon   *daemon.Daemon
	workerDaemon *daemon.Daemon
)

func TestMain(m *testing.M) {
	os.Exit(runTests(m))
}

func runTests(m *testing.M) int {
	ctx := context.Background()
	var err error
	testDaemon, err = daemon.Start(ctx, daemon.Options{
		Images:    []string{busyboxImage},
		PortCount: 1,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer stopDaemon(testDaemon)
	if err := testDaemon.SetEnvironment(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if err := testDaemon.InitSwarm(ctx); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}

	workerDaemon, err = daemon.Start(ctx, daemon.Options{Images: []string{busyboxImage}})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer stopDaemon(workerDaemon)
	if err := workerDaemon.JoinSwarm(ctx, testDaemon); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return m.Run()
}

func stopDaemon(stoppedDaemon *daemon.Daemon) {
	if err := stoppedDaemon.Stop(); err != nil {
		fmt.Fprintln(os.Stderr, err)
	}
}
