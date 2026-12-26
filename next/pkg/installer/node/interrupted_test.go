package node_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/volume"
	"github.com/moby/moby/client"

	"github.com/sntns/nemo/next/pkg/contract"
	"github.com/sntns/nemo/next/pkg/docker"
	"github.com/sntns/nemo/next/pkg/installer/node"
	"github.com/sntns/nemo/next/pkg/labels"
)

// gill is stopped while it waits for the container of an ended task to go: it does not
// know whether the volume is still in use.
func TestRemoveVolumeInterrupted(t *testing.T) {
	ctx, interrupt := context.WithCancel(t.Context())
	defer interrupt()
	server := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		response.Header().Set("Api-Version", "1.57")
		response.Header().Set("Content-Type", "application/json")
		if request.Method == http.MethodDelete {
			response.WriteHeader(http.StatusConflict)
			_, _ = response.Write([]byte(`{"message": "volume is in use - [c1]"}`))
			return
		}
		if strings.HasSuffix(request.URL.Path, "/containers/json") {
			_ = json.NewEncoder(response).Encode([]container.Summary{{
				ID:     "c1",
				State:  container.StateExited,
				Labels: map[string]string{"com.docker.swarm.task.id": "t1"},
			}})
			interrupt()
			return
		}
		_ = json.NewEncoder(response).Encode(volume.Volume{
			Name:   "shop_data",
			Labels: map[string]string{labels.Stack: "shop"},
		})
	}))
	defer server.Close()
	apiClient, err := client.New(client.WithHost("tcp://" + server.Listener.Addr().String()))
	if err != nil {
		t.Fatal(err)
	}

	response := node.AnswerNodeCommand(ctx, docker.New(apiClient), []string{"remove-volume", "shop", "shop_data"})
	if response.ErrorCode != contract.NodeErrorFailed {
		t.Errorf("expected the error code %q, got %q", contract.NodeErrorFailed, response.ErrorCode)
	}
	if !strings.Contains(response.Error, context.Canceled.Error()) {
		t.Errorf("expected the interruption, got %q", response.Error)
	}
}
