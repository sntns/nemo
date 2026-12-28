package compose_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/moby/moby/api/types/container"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/labels"
	"github.com/sntns/nemo/next/pkg/orchestrator"
	"github.com/sntns/nemo/next/pkg/orchestrator/compose"
	"github.com/sntns/nemo/next/pkg/plugin"
	"github.com/sntns/nemo/next/pkg/target"
)

// newLogDocker serves a Docker where the containers of the service web of the
// stack shop have these IDs. writeLogs answers for the logs of one of them.
func newLogDocker(t *testing.T, containerIDs []string, writeLogs func(containerID string, response http.ResponseWriter, request *http.Request)) *compose.Orchestrator {
	t.Helper()
	docker := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		response.Header().Set("Api-Version", "1.57")
		if strings.HasSuffix(request.URL.Path, "/containers/json") {
			var containers []container.Summary
			for _, containerID := range containerIDs {
				containers = append(containers, container.Summary{
					ID:     containerID,
					Names:  []string{"/shop-" + containerID},
					Labels: map[string]string{labels.Stack: "shop", labels.Installation: "web", labels.Service: "web"},
				})
			}
			_ = json.NewEncoder(response).Encode(containers)
			return
		}
		for _, containerID := range containerIDs {
			switch {
			case strings.HasSuffix(request.URL.Path, "/containers/"+containerID+"/json"):
				_ = json.NewEncoder(response).Encode(container.InspectResponse{
					ID:     containerID,
					Config: &container.Config{Tty: true},
				})
			case strings.HasSuffix(request.URL.Path, "/containers/"+containerID+"/logs"):
				writeLogs(containerID, response, request)
			}
		}
	}))
	t.Cleanup(docker.Close)
	openedOrchestrator, err := compose.Open(plugin.Config{
		Stack:    "shop",
		Endpoint: target.Endpoint{Host: "tcp://" + docker.Listener.Addr().String()},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := openedOrchestrator.Close(); err != nil {
			t.Error(err)
		}
	})
	return openedOrchestrator.(*compose.Orchestrator)
}

func TestGetServiceLogsOfInstallation(t *testing.T) {
	var filters string
	docker := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		response.Header().Set("Api-Version", "1.57")
		if strings.HasSuffix(request.URL.Path, "/containers/json") {
			filters = request.URL.Query().Get("filters")
			_, _ = io.WriteString(response, "[]")
		}
	}))
	t.Cleanup(docker.Close)
	openedOrchestrator, err := compose.Open(plugin.Config{
		Stack:    "shop",
		Endpoint: target.Endpoint{Host: "tcp://" + docker.Listener.Addr().String()},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := openedOrchestrator.Close(); err != nil {
			t.Error(err)
		}
	})

	_, err = openedOrchestrator.(*compose.Orchestrator).GetServiceLogs(t.Context(), "nginx", orchestrator.LogOptions{Installation: "admin"})
	if !errdefs.IsNotFound(err) {
		t.Errorf("expected an ErrNotFound, got %v", err)
	}
	if expected := labels.Installation + "=admin"; !strings.Contains(filters, expected) {
		t.Errorf("expected Docker to be asked for the label %s, got %s", expected, filters)
	}
}

func TestGetServiceLogs(t *testing.T) {
	t.Run("several containers read as one, up to an error", func(t *testing.T) {
		compose := newLogDocker(t, []string{"1", "2", "3"}, func(containerID string, response http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(response, "line of "+containerID+"\n")
			if containerID == "3" {
				_ = http.NewResponseController(response).Flush()
				panic(http.ErrAbortHandler)
			}
		})
		logs, err := compose.GetServiceLogs(t.Context(), "web", orchestrator.LogOptions{})
		if err != nil {
			t.Fatal(err)
		}
		defer logs.Close()
		lines, err := io.ReadAll(logs)
		if err == nil {
			t.Error("expected an error after a lost connection, got none")
		}
		if string(lines) != "line of 1\nline of 2\nline of 3\n" {
			t.Errorf("expected the lines of the three containers, got %q", lines)
		}
	})

	t.Run("followed at the same time, until they are closed", func(t *testing.T) {
		isSilentFollowed := make(chan struct{})
		isSilentEnded := make(chan struct{})
		compose := newLogDocker(t, []string{"silent", "talking"}, func(containerID string, response http.ResponseWriter, request *http.Request) {
			if containerID == "talking" {
				<-isSilentFollowed
				_, _ = io.WriteString(response, "beside\n")
				return
			}
			_ = http.NewResponseController(response).Flush()
			close(isSilentFollowed)
			<-request.Context().Done()
			close(isSilentEnded)
		})
		logs, err := compose.GetServiceLogs(t.Context(), "web", orchestrator.LogOptions{Follow: true})
		if err != nil {
			t.Fatal(err)
		}
		line := make([]byte, len("beside\n"))
		if _, err := io.ReadFull(logs, line); err != nil {
			t.Fatal(err)
		}
		if string(line) != "beside\n" {
			t.Errorf("expected the line of the other container, got %q", line)
		}
		if err := logs.Close(); err != nil {
			t.Error(err)
		}
		<-isSilentEnded
	})
}
