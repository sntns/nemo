//go:build integration

package main_test

import (
	"context"
	"fmt"
	"os"
	"testing"

	"github.com/sntns/nemo/next/internal/testutil/daemon"
	"github.com/sntns/nemo/next/internal/testutil/registry"
)

// testDaemon is the Docker of the tests of this package.
var testDaemon *daemon.Daemon

func TestMain(m *testing.M) {
	os.Exit(runTests(m))
}

func runTests(m *testing.M) int {
	ctx := context.Background()
	var err error
	testDaemon, err = daemon.Start(ctx, daemon.Options{
		Images: []string{busyboxImage, registry.Image},
		// The tests of private registries run at the same time on both orchestrators.
		PortCount: 2,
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
	return m.Run()
}

func stopDaemon(stoppedDaemon *daemon.Daemon) {
	if err := stoppedDaemon.Stop(); err != nil {
		fmt.Fprintln(os.Stderr, err)
	}
}
