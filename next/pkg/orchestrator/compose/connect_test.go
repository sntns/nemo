package compose_test

import (
	"strings"
	"testing"

	"github.com/sntns/nemo/next/pkg/orchestrator/compose"
	"github.com/sntns/nemo/next/pkg/plugin"
	"github.com/sntns/nemo/next/pkg/target"
)

// The endpoint of the manifest may have no address: it is then that of DOCKER_HOST.
func TestConnectError(t *testing.T) {
	t.Setenv("DOCKER_HOST", "tcp://ci:2376")
	openedOrchestrator, err := compose.Open(plugin.Config{
		Stack:    "shop",
		Endpoint: target.Endpoint{CA: []byte("none")},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = openedOrchestrator.GetIdentity(t.Context())
	const expectedError = "cannot connect to the Docker of the target: tcp://ci:2376: "
	if err == nil || !strings.HasPrefix(err.Error(), expectedError) {
		t.Errorf("expected the error %q, got %v", expectedError, err)
	}
}
