package compose_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/labels"
	"github.com/sntns/nemo/next/pkg/orchestrator/compose"
	"github.com/sntns/nemo/next/pkg/plugin"
	"github.com/sntns/nemo/next/pkg/target"
)

// networkDocker is a Docker that has the network shop_default of the stack shop,
// with containers on it. It answers each change that it is asked, and notes it.
type networkDocker struct {
	mutex      sync.Mutex
	containers []container.Summary
	// failures are the changes that fail, each once.
	failures map[string]string
	changes  []string
}

func (docker *networkDocker) ServeHTTP(response http.ResponseWriter, request *http.Request) {
	docker.mutex.Lock()
	defer docker.mutex.Unlock()
	response.Header().Set("Api-Version", "1.57")
	response.Header().Set("Content-Type", "application/json")
	_, path, _ := strings.Cut(strings.TrimPrefix(request.URL.Path, "/"), "/")

	if request.Method == http.MethodGet || request.Method == http.MethodHead {
		switch {
		case path == "networks":
			_ = json.NewEncoder(response).Encode([]network.Summary{{Network: network.Network{
				Name:   "shop_default",
				ID:     "former",
				Driver: "bridge",
				Labels: map[string]string{labels.Stack: "shop", labels.Hash: "sha256:1"},
			}}})
		case path == "containers/json":
			_ = json.NewEncoder(response).Encode(docker.containers)
		case strings.HasPrefix(path, "containers/"):
			_ = json.NewEncoder(response).Encode(container.InspectResponse{
				NetworkSettings: &container.NetworkSettings{Networks: map[string]*network.EndpointSettings{
					"shop_default": {Aliases: []string{"web"}, NetworkID: "former"},
				}},
			})
		}
		return
	}

	var body struct {
		Container      string
		Labels         map[string]string
		EndpointConfig *network.EndpointSettings
	}
	if request.Method == http.MethodPost {
		_ = json.NewDecoder(request.Body).Decode(&body)
	}
	change := request.Method + " " + path
	if body.Container != "" {
		change += " " + body.Container
	}
	if body.EndpointConfig != nil {
		change += " as " + strings.Join(body.EndpointConfig.Aliases, ",")
	}
	if body.Labels != nil {
		change += " " + body.Labels[labels.Hash]
	}
	docker.changes = append(docker.changes, change)
	if message, ok := docker.failures[change]; ok {
		response.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(response).Encode(map[string]string{"message": message})
		return
	}
	if path == "networks/create" {
		response.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(response).Encode(network.CreateResponse{ID: "made-of-" + body.Labels[labels.Hash]})
	}
}

func TestRecreateNetwork(t *testing.T) {
	const web = "web000000000"
	const api = "api000000000"
	stackLabels := func(service string) map[string]string {
		return map[string]string{labels.Stack: "shop", labels.Installation: service, labels.Service: service}
	}
	stackContainers := []container.Summary{
		{ID: web, Names: []string{"/shop-web-1"}, Labels: stackLabels("web")},
		{ID: api, Names: []string{"/shop-api-1"}, Labels: stackLabels("api")},
	}

	tests := []struct {
		name            string
		containers      []container.Summary
		failures        map[string]string
		expectedChanges []string
		expectedKind    error
		expectedErrors  []string
	}{
		{
			name:       "under the containers of the stack",
			containers: stackContainers,
			expectedChanges: []string{
				"POST networks/shop_default/disconnect " + web,
				"POST networks/shop_default/disconnect " + api,
				"DELETE networks/former",
				"POST networks/create sha256:2",
				"POST networks/made-of-sha256:2/connect " + web + " as web",
				"POST networks/made-of-sha256:2/connect " + api + " as web",
			},
		},
		{
			name:           "under a container of a person",
			containers:     append(slices.Clone(stackContainers), container.Summary{ID: "debug0000000", Names: []string{"/debug"}}),
			expectedKind:   errdefs.ErrConflict,
			expectedErrors: []string{"network shop_default is used by debug, which does not belong to stack shop"},
		},
		{
			name:       "a container that does not leave",
			containers: stackContainers,
			failures:   map[string]string{"POST networks/shop_default/disconnect " + api: "busy"},
			expectedChanges: []string{
				"POST networks/shop_default/disconnect " + web,
				"POST networks/shop_default/disconnect " + api,
				"POST networks/former/connect " + web + " as web",
			},
			expectedErrors: []string{"disconnecting shop-api-1 from network shop_default: ", "busy"},
		},
		{
			name:       "a network that is not removed",
			containers: stackContainers[:1],
			failures:   map[string]string{"DELETE networks/former": "network shop_default has active endpoints"},
			expectedChanges: []string{
				"POST networks/shop_default/disconnect " + web,
				"DELETE networks/former",
				"POST networks/former/connect " + web + " as web",
			},
			expectedKind:   errdefs.ErrConflict,
			expectedErrors: []string{"network shop_default is in use: "},
		},
		{
			name:       "a declaration that Docker refuses",
			containers: stackContainers[:1],
			failures:   map[string]string{"POST networks/create sha256:2": "no such driver"},
			expectedChanges: []string{
				"POST networks/shop_default/disconnect " + web,
				"DELETE networks/former",
				"POST networks/create sha256:2",
				"POST networks/create sha256:1",
				"POST networks/made-of-sha256:1/connect " + web + " as web",
			},
			expectedErrors: []string{"creating network shop_default: ", "no such driver"},
		},
		{
			name:       "a network that cannot be made any more",
			containers: stackContainers[:1],
			failures: map[string]string{
				"POST networks/create sha256:2": "no such driver",
				"POST networks/create sha256:1": "no address left",
			},
			expectedChanges: []string{
				"POST networks/shop_default/disconnect " + web,
				"DELETE networks/former",
				"POST networks/create sha256:2",
				"POST networks/create sha256:1",
			},
			expectedErrors: []string{
				"the services of stack shop run without network shop_default. Run nemo up to reconnect them: ",
				"no such driver",
				"no address left",
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			docker := &networkDocker{containers: tc.containers, failures: tc.failures}
			server := httptest.NewServer(docker)
			defer server.Close()
			openedOrchestrator, err := compose.Open(plugin.Config{
				Stack:    "shop",
				Endpoint: target.Endpoint{Host: "tcp://" + server.Listener.Addr().String()},
			})
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = openedOrchestrator.Close() }()

			err = openedOrchestrator.(*compose.Orchestrator).RecreateNetwork(t.Context(), target.Network{Name: "shop_default", Hash: "sha256:2"})

			if !slices.Equal(docker.changes, tc.expectedChanges) {
				t.Errorf("expected the changes\n%s\ngot\n%s", strings.Join(tc.expectedChanges, "\n"), strings.Join(docker.changes, "\n"))
			}
			if len(tc.expectedErrors) == 0 && err != nil {
				t.Errorf("expected no error, got %v", err)
			}
			if tc.expectedKind != nil && !errors.Is(err, tc.expectedKind) {
				t.Errorf("expected %v, got %v", tc.expectedKind, err)
			}
			for _, expectedText := range tc.expectedErrors {
				if err == nil || !strings.Contains(err.Error(), expectedText) {
					t.Errorf("expected the error %q, got %v", expectedText, err)
				}
			}
		})
	}
}
