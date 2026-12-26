//go:build integration

package swarm_test

import (
	"fmt"
	"maps"
	"testing"
	"time"

	"github.com/moby/moby/api/types/container"
	api "github.com/moby/moby/api/types/swarm"
)

func TestListServicesInEachState(t *testing.T) {
	env := newSwarmEnv(t)

	env.createService(newServiceSpec("", newAttachment("runs")))

	globalSpec := newServiceSpec("", newAttachment("global"))
	globalSpec.Mode = api.ServiceMode{Global: &api.GlobalService{}}
	env.createService(globalSpec)

	withoutReplicaSpec := newServiceSpec("", newAttachment("without-replica"))
	withoutReplicaSpec.Mode.Replicated.Replicas = new(uint64(0))
	env.createService(withoutReplicaSpec)

	jobSpec := newServiceSpec("", newAttachment("job"))
	jobSpec.Mode = api.ServiceMode{ReplicatedJob: &api.ReplicatedJob{}}
	jobSpec.TaskTemplate.ContainerSpec.Command = []string{"true"}
	env.createService(jobSpec)

	globalJobSpec := newServiceSpec("", newAttachment("global-job"))
	globalJobSpec.Mode = api.ServiceMode{GlobalJob: &api.GlobalJob{}}
	globalJobSpec.TaskTemplate.ContainerSpec.Command = []string{"true"}
	env.createService(globalJobSpec)

	failedSpec := newServiceSpec("", newAttachment("failed"))
	failedSpec.TaskTemplate.ContainerSpec.Command = []string{"sh", "-c", "exit 3"}
	env.createService(failedSpec)

	failedJobSpec := newServiceSpec("", newAttachment("failed-job"))
	failedJobSpec.Mode = api.ServiceMode{ReplicatedJob: &api.ReplicatedJob{}}
	failedJobSpec.TaskTemplate.ContainerSpec.Command = []string{"false"}
	env.createService(failedJobSpec)

	withoutNodeSpec := newServiceSpec("", newAttachment("without-node"))
	withoutNodeSpec.TaskTemplate.Placement = &api.Placement{Constraints: []string{"node.labels.disk==ssd"}}
	env.createService(withoutNodeSpec)

	withoutImageSpec := newServiceSpec("", newAttachment("without-image"))
	withoutImageSpec.TaskTemplate.ContainerSpec.Image = "localhost:5071/none:1"
	env.createService(withoutImageSpec)

	unhealthySpec := newServiceSpec("", newAttachment("unhealthy"))
	unhealthySpec.TaskTemplate.ContainerSpec.Healthcheck = &container.HealthConfig{
		Test:     []string{"CMD", "false"},
		Interval: time.Second,
		Retries:  100,
	}
	env.createService(unhealthySpec)

	nodeCount := len(env.listNodeClients())
	expectedServices := map[string]string{
		"runs":            "running 1/1",
		"global":          fmt.Sprintf("running %d/%d", nodeCount, nodeCount),
		"without-replica": "running 0/0",
		"job":             "complete 1/1",
		"global-job":      fmt.Sprintf("complete %d/%d", nodeCount, nodeCount),
		"failed":          "failed 0/1",
		"failed-job":      "failed 0/1",
		"without-node":    "pending 0/1",
		"without-image":   "rejected 0/1",
		"unhealthy":       "starting 0/1",
	}
	shop := env.openStack("shop")
	var foundServices map[string]string
	deadline := time.Now().Add(20 * time.Second) // Swarm takes a moment to reach each state
	for time.Now().Before(deadline) {
		services, err := shop.ListServices(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		foundServices = map[string]string{}
		for _, service := range services {
			foundServices[service.Name] = fmt.Sprintf("%s %d/%d", service.State, service.Running, service.Desired)
		}
		if maps.Equal(foundServices, expectedServices) {
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Errorf("expected the services %v, got %v", expectedServices, foundServices)
}
