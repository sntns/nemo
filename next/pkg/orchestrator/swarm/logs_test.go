package swarm_test

import (
	"io"
	"testing"

	api "github.com/moby/moby/api/types/swarm"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/labels"
	"github.com/sntns/nemo/next/pkg/orchestrator"
)

// Two installations of a stack may each have a service of the same name.
func TestGetServiceLogs(t *testing.T) {
	newService := func(serviceID, installation string) api.Service {
		return api.Service{
			ID: serviceID,
			Spec: api.ServiceSpec{
				Annotations: api.Annotations{
					Name: "shop_" + installation + "_nginx",
					Labels: map[string]string{
						labels.Stack:        "shop",
						labels.Installation: installation,
						labels.Service:      "nginx",
					},
				},
			},
		}
	}
	docker := &managerDocker{
		services: []api.Service{
			newService("s2", "web"),
			newService("s1", "admin"),
		},
		serviceOutputs: map[string]string{
			"s1": "line of admin\n",
			"s2": "line of web\n",
		},
	}

	logs, err := openManager(t, docker, nil).GetServiceLogs(t.Context(), "nginx", orchestrator.LogOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer logs.Close()
	lines, err := io.ReadAll(logs)
	if err != nil {
		t.Fatal(err)
	}
	expectedLines := "line of admin\nline of web\n"
	if string(lines) != expectedLines {
		t.Errorf("expected the lines %q, got %q", expectedLines, lines)
	}

	adminLogs, err := openManager(t, docker, nil).GetServiceLogs(t.Context(), "nginx", orchestrator.LogOptions{Installation: "admin"})
	if err != nil {
		t.Fatal(err)
	}
	defer adminLogs.Close()
	adminLines, err := io.ReadAll(adminLogs)
	if err != nil {
		t.Fatal(err)
	}
	if string(adminLines) != "line of admin\n" {
		t.Errorf("expected only the line of admin, got %q", adminLines)
	}
}

func TestGetServiceLogsOfMissingService(t *testing.T) {
	_, err := openManager(t, &managerDocker{}, nil).GetServiceLogs(t.Context(), "nginx", orchestrator.LogOptions{})
	if !errdefs.IsNotFound(err) {
		t.Errorf("expected errdefs.ErrNotFound, got %v", err)
	}
}
