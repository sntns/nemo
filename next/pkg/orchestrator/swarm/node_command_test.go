package swarm_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/moby/moby/api/types/mount"
	api "github.com/moby/moby/api/types/swarm"
	"github.com/moby/moby/api/types/system"

	"github.com/sntns/nemo/next/pkg/orchestrator"
	"github.com/sntns/nemo/next/pkg/orchestrator/swarm"
	"github.com/sntns/nemo/next/pkg/plugin"
	"github.com/sntns/nemo/next/pkg/target"
)

// The job that a killed nemo left is removed by its name.
func TestNodeJob(t *testing.T) {
	var removedServices []string
	var created api.ServiceSpec
	docker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Api-Version", "1.57")
		switch {
		case strings.HasSuffix(r.URL.Path, "/info"):
			_ = json.NewEncoder(w).Encode(system.Info{Name: "vm1", Swarm: api.Info{NodeID: "n1"}})
		case strings.HasSuffix(r.URL.Path, "/nodes"):
			_ = json.NewEncoder(w).Encode([]api.Node{
				{ID: "n1", Spec: api.NodeSpec{Availability: api.NodeAvailabilityActive}},
				{ID: "n2", Spec: api.NodeSpec{Availability: api.NodeAvailabilityActive}},
			})
		case strings.HasSuffix(r.URL.Path, "/services/create"):
			_ = json.NewDecoder(r.Body).Decode(&created)
			w.WriteHeader(http.StatusInternalServerError)
		case r.Method == http.MethodDelete:
			removedServices = append(removedServices, r.URL.Path)
		case strings.HasSuffix(r.URL.Path, "/services"), strings.HasSuffix(r.URL.Path, "/tasks"):
			_, _ = w.Write([]byte("[]"))
		}
	}))
	defer docker.Close()
	openedOrchestrator, err := swarm.Open(plugin.Config{
		Stack:        "shop",
		Endpoint:     target.Endpoint{Host: "tcp://" + docker.Listener.Addr().String()},
		GetGillImage: func() string { return "registry.example.com/gill:1" },
		Keychain:     authn.NewMultiKeychain(),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := openedOrchestrator.Close(); err != nil {
			t.Error(err)
		}
	}()

	err = openedOrchestrator.(orchestrator.ImageRemover).RemoveImage(t.Context(), "shop/api:1")

	if err == nil {
		t.Fatal("expected an error for a job that Docker refused, got none")
	}
	const name = "nemo-node-b4702fcfb43a"
	if len(removedServices) != 1 || !strings.HasSuffix(removedServices[0], "/services/"+name) || created.Name != name {
		t.Errorf("expected the job to be created again under the same name, got the removals %q and the creation of %s", removedServices, created.Name)
	}
	if created.Labels["io.nemo.run-stack"] != "shop" || len(created.Labels) != 1 || created.Mode.GlobalJob == nil {
		t.Errorf("expected a global job with only the label of the stack, got the labels %v and the mode %+v", created.Labels, created.Mode)
	}
	container := created.TaskTemplate.ContainerSpec
	if !slices.Equal(container.Command, []string{"/gill", "node"}) || !slices.Equal(container.Args, []string{"remove-image", "shop", "shop/api:1"}) {
		t.Errorf("expected gill node remove-image shop shop/api:1, got %q %q", container.Command, container.Args)
	}
	if !slices.Equal(container.Env, []string{"NEMO_NODE={{.Node.ID}}"}) {
		t.Errorf("expected only NEMO_NODE in the environment, got %q", container.Env)
	}
	expectedMounts := []mount.Mount{{Type: mount.TypeBind, Source: "/var/run/docker.sock", Target: "/var/run/docker.sock"}}
	if !slices.Equal(container.Mounts, expectedMounts) {
		t.Errorf("expected the mounts %+v, got %+v", expectedMounts, container.Mounts)
	}
}
