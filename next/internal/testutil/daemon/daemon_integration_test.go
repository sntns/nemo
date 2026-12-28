//go:build integration

package daemon

import (
	"strings"
	"testing"

	"github.com/moby/moby/client"

	"github.com/sntns/nemo/next/internal/testutil"
	"github.com/sntns/nemo/next/pkg/errdefs"
)

// The Docker of a test is not that of this machine, and nothing is left of it.
func TestStartAndStop(t *testing.T) {
	const busyboxImage = "busybox:1.37"
	testDaemon, err := Start(t.Context(), Options{Images: []string{busyboxImage}})
	if err != nil {
		t.Fatal(err)
	}
	localClient, err := testutil.NewLocalDockerClient()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = localClient.Close() }()

	localInfo, err := localClient.Info(t.Context(), client.InfoOptions{})
	if err != nil {
		t.Fatal(err)
	}
	testInfo, err := testDaemon.Client.Info(t.Context(), client.InfoOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if testInfo.Info.ID == localInfo.Info.ID {
		t.Error("expected another Docker than that of this machine")
	}
	if _, err := testDaemon.Client.ImageInspect(t.Context(), busyboxImage); err != nil {
		t.Errorf("expected the Docker to have %s, got %v", busyboxImage, err)
	}

	if err := testDaemon.Stop(); err != nil {
		t.Fatal(err)
	}
	_, err = localClient.ContainerInspect(t.Context(), testDaemon.containerID, client.ContainerInspectOptions{})
	if !errdefs.IsNotFound(err) {
		t.Errorf("expected no container left, got %v", err)
	}
}

func TestWaitForDockerThatEnded(t *testing.T) {
	testDaemon, err := Start(t.Context(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := testDaemon.localClient.ContainerKill(t.Context(), testDaemon.containerID, client.ContainerKillOptions{}); err != nil {
		t.Fatal(err)
	}

	err = testDaemon.waitUntilReady(t.Context())
	if err == nil || !strings.Contains(err.Error(), "ended as soon as it started") {
		t.Errorf("expected that the Docker ended, got %v", err)
	}
	if err := testDaemon.Stop(); err != nil {
		t.Errorf("expected Stop to accept a Docker that ended, got %v", err)
	}
}
