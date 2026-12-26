package engine

import (
	"io"
	"slices"
	"testing"

	"github.com/sntns/nemo/next/pkg/orchestrator"
	"github.com/sntns/nemo/next/pkg/records/memory"
)

// discardCloser is a writer of logs that keeps nothing.
type discardCloser struct {
	io.Writer
}

func (discardCloser) Close() error { return nil }

// Two installations have a service nginx: its logs are those of both, and are read once.
func TestLogsOfServicesWithSameName(t *testing.T) {
	world := newFakeWorld(t)
	for _, installationName := range []string{"admin", "web"} {
		world.target.AddService("shop", orchestrator.Service{Installation: installationName, Name: "nginx"}, "GET /\n")
	}
	world.target.AddService("shop", orchestrator.Service{Installation: "web", Name: "php"}, "ready\n")
	stack := Stack{
		Manifest:       decodeManifest(t, shopManifest),
		RecordsBackend: memory.New(nil),
	}

	var openedServices []string
	err := world.engine.Logs(t.Context(), stack, nil, LogsOptions{}, func(serviceName string) io.WriteCloser {
		openedServices = append(openedServices, serviceName)
		return discardCloser{io.Discard}
	})
	if err != nil {
		t.Fatal(err)
	}
	expectedServices := []string{"nginx", "php"}
	if !slices.Equal(openedServices, expectedServices) {
		t.Errorf("expected the logs of %q, got %q", expectedServices, openedServices)
	}
}
