//go:build integration

package swarm_test

import (
	"errors"
	"maps"
	"reflect"
	"strconv"
	"testing"
	"time"

	api "github.com/moby/moby/api/types/swarm"
	"github.com/moby/moby/client"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/orchestrator/orchestratortest"
	"github.com/sntns/nemo/next/pkg/target"
)

// newServiceSpecsOfEveryKind describes a service of each kind that Swarm treats in its own
// way, on the network shop_default.
func newServiceSpecsOfEveryKind(t *testing.T) []api.ServiceSpec {
	t.Helper()
	replicated := newServiceSpec("shop_default", newAttachment("replicated"))
	replicated.Mode.Replicated.Replicas = new(uint64(3))
	// An update that Swarm would undo does not go back to a stopped service.
	replicated.UpdateConfig = &api.UpdateConfig{
		Parallelism:   1,
		FailureAction: api.UpdateFailureActionRollback,
	}

	global := newServiceSpec("shop_default", newAttachment("global"))
	global.Mode = api.ServiceMode{Global: &api.GlobalService{}}

	placed := newServiceSpec("shop_default", newAttachment("placed"))
	placed.Mode = api.ServiceMode{Global: &api.GlobalService{}}
	placed.TaskTemplate.Placement = &api.Placement{Constraints: []string{"node.role==manager"}}

	job := newServiceSpec("shop_default", newAttachment("job"))
	job.Mode = api.ServiceMode{ReplicatedJob: &api.ReplicatedJob{}}
	job.TaskTemplate.ContainerSpec.Command = []string{"true"}

	globalJob := newServiceSpec("shop_default", newAttachment("global-job"))
	globalJob.Mode = api.ServiceMode{GlobalJob: &api.GlobalJob{}}
	globalJob.TaskTemplate.ContainerSpec.Command = []string{"true"}

	onBothNetworks := newServiceSpec("shop_default", newAttachment("both"))
	onBothNetworks.TaskTemplate.Networks = append(onBothNetworks.TaskTemplate.Networks, api.NetworkAttachmentConfig{
		Target:  "shop_other",
		Aliases: []string{"both.other"},
	})

	slow := newServiceSpec("shop_default", newAttachment("slow"))
	slow.TaskTemplate.ContainerSpec.Command = []string{"sleep", "100000"}
	slow.TaskTemplate.ContainerSpec.StopGracePeriod = new(3 * time.Second)

	web := newServiceSpec("shop_default", newAttachment("web"))
	web.TaskTemplate.ContainerSpec.Command = []string{"sh", "-c", "httpd -p 80 -h /etc; " + waitCommand}
	publishedPort, err := strconv.ParseUint(testDaemon.Ports[0], 10, 32)
	if err != nil {
		t.Fatal(err)
	}
	web.EndpointSpec = &api.EndpointSpec{
		Ports: []api.PortConfig{
			{TargetPort: 80, PublishedPort: uint32(publishedPort)},
		},
	}

	return []api.ServiceSpec{replicated, global, placed, job, globalJob, onBothNetworks, slow, web}
}

// Each service has the same specification after it, but for the ID of the network, and
// is on it. The time that it is stopped is that of the slowest to stop.
func TestRecreateNetworkUnderServices(t *testing.T) {
	env := newSwarmEnv(t)
	shop := env.openStack("shop")
	declaredNetwork := target.Network{Name: "shop_default", Hash: "sha256:1"}
	otherNetwork := target.Network{Name: "shop_other", Hash: "sha256:2"}
	for _, network := range []target.Network{declaredNetwork, otherNetwork} {
		if err := shop.CreateNetwork(t.Context(), network); err != nil {
			t.Fatal(err)
		}
	}
	var serviceIDs []string
	for _, serviceSpec := range newServiceSpecsOfEveryKind(t) {
		serviceIDs = append(serviceIDs, env.createService(serviceSpec))
	}
	outsideID := env.createService(newServiceSpec("shop_other", newAttachment("outside")))
	for _, serviceID := range serviceIDs {
		env.waitForTasks(serviceID)
	}
	env.waitForTasks(outsideID)

	formerSpecs := map[string]api.ServiceSpec{}
	for _, serviceID := range serviceIDs {
		formerSpecs[serviceID] = env.inspectService(serviceID).Spec
	}
	formerOutsideVersion := env.inspectService(outsideID).Version
	formerInspection := env.inspectNetwork(shop, declaredNetwork)
	if len(formerInspection.Attachments) != len(serviceIDs) {
		t.Fatalf("expected %d services on the network, got %+v", len(serviceIDs), formerInspection.Attachments)
	}
	stopMeasure := orchestratortest.MeasureDowntime(t, "http://127.0.0.1:"+testDaemon.Ports[0]+"/passwd")

	declaredNetwork.Hash = "sha256:3"
	declaredNetwork.Options = map[string]string{"com.docker.network.driver.mtu": "1400"}
	recreateStart := time.Now()
	if err := shop.RecreateNetwork(t.Context(), declaredNetwork); err != nil {
		t.Fatal(err)
	}
	recreateDuration := time.Since(recreateStart)
	for _, serviceID := range serviceIDs {
		env.waitForTasks(serviceID)
	}
	t.Logf(
		"made again in %s, all run after %s; the longest time without an answer of the published port is %s",
		recreateDuration.Round(time.Millisecond),
		time.Since(recreateStart).Round(time.Millisecond),
		stopMeasure().Round(time.Millisecond),
	)

	inspection := env.inspectNetwork(shop, declaredNetwork)
	if inspection.ID == formerInspection.ID {
		t.Errorf("expected another network than %s", formerInspection.ID)
	}
	if inspection.Network.Hash != declaredNetwork.Hash {
		t.Errorf("expected the hash %s, got %s", declaredNetwork.Hash, inspection.Network.Hash)
	}
	if !maps.Equal(inspection.Network.Options, declaredNetwork.Options) {
		t.Errorf("expected the options %v, got %v", declaredNetwork.Options, inspection.Network.Options)
	}
	if len(inspection.Attachments) != len(serviceIDs) {
		t.Errorf("expected %d services on the network, got %+v", len(serviceIDs), inspection.Attachments)
	}
	for _, serviceID := range serviceIDs {
		expectedSpec := formerSpecs[serviceID]
		for i, attachment := range expectedSpec.TaskTemplate.Networks {
			if attachment.Target == formerInspection.ID {
				expectedSpec.TaskTemplate.Networks[i].Target = inspection.ID
			}
		}
		serviceSpec := env.inspectService(serviceID).Spec
		if !reflect.DeepEqual(serviceSpec, expectedSpec) {
			t.Errorf("expected %s to be\n%+v\ngot\n%+v", serviceSpec.Name, expectedSpec, serviceSpec)
		}
	}
	if env.inspectService(outsideID).Version != formerOutsideVersion {
		t.Error("expected a service that is not on the network to stay as it was")
	}
}

// Swarm forgets at once the tasks of a service that is stopped and taken off a network
// together. Their containers are still on it, and it keeps its name.
func TestRecreateNetworkWithForgottenTasks(t *testing.T) {
	env := newSwarmEnv(t)
	shop := env.openStack("shop")
	if err := shop.CreateNetwork(t.Context(), target.Network{Name: "shop_default", Hash: "sha256:1"}); err != nil {
		t.Fatal(err)
	}
	slowSpec := newServiceSpec("shop_default", newAttachment("slow"))
	slowSpec.Mode.Replicated.Replicas = new(uint64(3))
	slowSpec.TaskTemplate.ContainerSpec.Command = []string{"sleep", "100000"}
	slowSpec.TaskTemplate.ContainerSpec.StopGracePeriod = new(5 * time.Second)
	slowID := env.createService(slowSpec)
	env.waitForTasks(slowID)

	slowService := env.inspectService(slowID)
	slowService.Spec.Mode.Replicated.Replicas = new(uint64(0))
	slowService.Spec.TaskTemplate.Networks = nil
	_, err := env.managerClient.ServiceUpdate(t.Context(), slowID, client.ServiceUpdateOptions{
		Version: slowService.Version,
		Spec:    slowService.Spec,
	})
	if err != nil {
		t.Fatal(err)
	}
	env.waitFor("Swarm to forget the tasks", func() bool {
		return env.countTasks() == 0
	})

	if err := shop.RecreateNetwork(t.Context(), target.Network{Name: "shop_default", Hash: "sha256:2"}); err != nil {
		t.Fatal(err)
	}
}

// Swarm answers before the tasks are gone, and the name is free only once they are.
func TestRemoveNetworkWaitsForTasks(t *testing.T) {
	env := newSwarmEnv(t)
	shop := env.openStack("shop")
	declaredNetwork := target.Network{Name: "shop_default", Hash: "sha256:1"}
	if err := shop.CreateNetwork(t.Context(), declaredNetwork); err != nil {
		t.Fatal(err)
	}
	slowSpec := newServiceSpec("shop_default", newAttachment("slow"))
	slowSpec.Mode = api.ServiceMode{Global: &api.GlobalService{}}
	slowSpec.TaskTemplate.ContainerSpec.Command = []string{"sleep", "100000"}
	slowSpec.TaskTemplate.ContainerSpec.StopGracePeriod = new(3 * time.Second)
	slowID := env.createService(slowSpec)
	env.waitForTasks(slowID)

	err := shop.RemoveNetwork(t.Context(), "shop_default")
	if !errors.Is(err, errdefs.ErrConflict) {
		t.Fatalf("expected a conflict while a service is on the network, got %v", err)
	}

	env.removeService(slowID)
	if err := shop.RemoveNetwork(t.Context(), "shop_default"); err != nil {
		t.Fatal(err)
	}
	if err := shop.CreateNetwork(t.Context(), declaredNetwork); err != nil {
		t.Fatalf("expected the name of the network to be free, got %v", err)
	}
}
