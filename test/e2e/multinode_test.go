//go:build integration

package e2e

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/moby/moby/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sntns/nemo/pkg/labels"
)

// dind is the Docker each machine of the swarm runs, as a container.
const dind = "docker:29-dind"

// machine is a machine of a swarm of the bench: a Docker in a container.
type machine struct {
	name string
	api  client.APIClient
	host string
}

// swarmOfTwo runs a swarm of two machines, a manager and a worker. Each runs a
// registry on its loopback at the address the bench pushes to, all of them on
// one volume: as machines that each pull from a registry at the same address,
// on a bucket they share. It returns the machines and that address.
func swarmOfTwo(t *testing.T) ([]machine, string) {
	t.Helper()
	suffix := make([]byte, 3)
	_, _ = rand.Read(suffix)
	prefix := "nemo-e2e-" + hex.EncodeToString(suffix)
	// A volume rather than a directory of the test: the registries write it as root.
	storage := prefix + "-storage"
	port := strconv.Itoa(freePort(t))
	registry := "127.0.0.1:" + port

	docker := func(args ...string) string {
		t.Helper()
		output, err := exec.Command("docker", args...).CombinedOutput()
		require.NoError(t, err, "docker %s: %s", strings.Join(args, " "), output)
		return strings.TrimSpace(string(output))
	}
	docker("pull", "-q", "registry:2")
	docker("volume", "create", storage)
	t.Cleanup(func() { _ = exec.Command("docker", "volume", "rm", "-f", storage).Run() })
	docker("run", "-d", "--rm", "--name", prefix+"-registry", "-p", registry+":5000", "-v", storage+":/var/lib/registry", "registry:2")
	t.Cleanup(func() { _ = exec.Command("docker", "rm", "-f", "-v", prefix+"-registry").Run() })

	var machines []machine
	for _, role := range []string{"manager", "worker"} {
		name := prefix + "-" + role
		docker("run", "-d", "--privileged", "--name", name, "-e", "DOCKER_TLS_CERTDIR=", "-p", "127.0.0.1::2375", "-v", storage+":/registry", dind)
		t.Cleanup(func() { _ = exec.Command("docker", "rm", "-f", "-v", name).Run() })
		published := docker("port", name, "2375")
		host := "tcp://" + strings.Split(published, "\n")[0]
		api, err := client.New(client.WithHost(host))
		require.NoError(t, err)
		t.Cleanup(func() { api.Close() })
		require.Eventually(t, func() bool {
			_, err := api.Ping(t.Context(), client.PingOptions{})
			return err == nil
		}, time.Minute, time.Second, "the Docker of %s", name)

		load := exec.Command("sh", "-c", fmt.Sprintf("docker save registry:2 | docker -H %s load -q", host))
		output, err := load.CombinedOutput()
		require.NoError(t, err, "loading the registry on %s: %s", name, output)
		docker("-H", host, "run", "-d", "--restart", "always", "-p", registry+":5000", "-v", "/registry:/var/lib/registry", "registry:2")
		machines = append(machines, machine{name: name, api: api, host: host})
	}

	address := docker("inspect", "-f", "{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}", machines[0].name)
	docker("-H", machines[0].host, "swarm", "init", "--advertise-addr", address)
	token := docker("-H", machines[0].host, "swarm", "join-token", "-q", "worker")
	docker("-H", machines[1].host, "swarm", "join", "--token", token, address+":2377")
	return machines, registry
}

// spreadBundles builds the bundle spread at two versions, each with an image
// of its own, and pushes them to the registry.
func spreadBundles(t *testing.T, registry string) {
	t.Helper()
	root, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}").Output()
	require.NoError(t, err)
	tree := strings.TrimSpace(string(root))
	images := t.TempDir()
	for _, version := range []string{"0.0.1", "0.0.2"} {
		context := filepath.Join(images, version)
		require.NoError(t, os.MkdirAll(context, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(context, "Dockerfile"), []byte("FROM busybox:1.37\nLABEL nemo.e2e.version="+version+"\n"), 0o644))
		layout := filepath.Join(images, version+".oci")
		bundle := filepath.Join(images, "spread-"+version+".oci")
		for _, step := range [][]string{
			{"docker", "buildx", "build", "--provenance=false", "--output", "type=oci,dest=" + layout + ",tar=false", context},
			{filepath.Join(work, "nemo"), "bundle", "build", "-f", filepath.Join(tree, "test", "e2e", "testdata", "spread", "compose.yaml"),
				"--version", version, "--image", "busybox:1.37=oci:" + layout, "--installer", "oci:" + filepath.Join(work, "gill.oci"), "-o", "oci:" + bundle},
			{filepath.Join(work, "nemo"), "bundle", "copy", "oci:" + bundle, "docker://" + registry + "/multi/spread:" + version},
		} {
			command := exec.Command(step[0], step[1:]...)
			command.Dir = tree
			command.Env = append(os.Environ(), "GOCOVERDIR="+filepath.Join(work, "cover"))
			output, err := command.CombinedOutput()
			require.NoError(t, err, "%s: %s", strings.Join(step, " "), output)
		}
	}
}

// references are the references of the repository each machine holds.
func references(t *testing.T, machines []machine, repository string) map[string][]string {
	t.Helper()
	found := map[string][]string{}
	for _, machine := range machines {
		listed, err := machine.api.ImageList(t.Context(), client.ImageListOptions{})
		require.NoError(t, err)
		for _, summary := range listed.Items {
			for _, name := range slices.Concat(summary.RepoDigests, summary.RepoTags) {
				if strings.HasPrefix(name, repository+"@") {
					found[machine.name] = append(found[machine.name], name)
				}
			}
		}
		slices.Sort(found[machine.name])
		found[machine.name] = slices.Compact(found[machine.name])
	}
	return found
}

// volumes are the names of the stack's volumes each machine holds.
func volumes(t *testing.T, machines []machine, stack string) map[string][]string {
	t.Helper()
	found := map[string][]string{}
	for _, machine := range machines {
		listed, err := machine.api.VolumeList(t.Context(), client.VolumeListOptions{Filters: client.Filters{}.Add("label", labels.Stack+"="+stack)})
		require.NoError(t, err)
		for _, volume := range listed.Items {
			found[machine.name] = append(found[machine.name], volume.Name)
		}
	}
	return found
}

// On a swarm of two machines, each keeps the images of the version the stack
// runs, and the volumes, when the stack goes down; the next version's up
// removes the former's images from both; a purge removes the images and the
// volumes from both.
func TestStack_cleansEveryMachineOfASwarm(t *testing.T) {
	machines, registry := swarmOfTwo(t)
	t.Setenv("DOCKER_HOST", machines[0].host)
	spreadBundles(t, registry)
	s := newStack(t)
	repository := registry + "/multi/spread"

	up := func(version string) {
		t.Helper()
		manifest := fmt.Sprintf(`name: %s
records: home
target:
  orchestrator: swarm
  configuration:
    images: registry
installations:
  - name: spread
    bundle:
      version: %s
`, s.name, version)
		path := filepath.Join(t.TempDir(), "stack.yaml")
		require.NoError(t, os.WriteFile(path, []byte(manifest), 0o644))
		_, err := s.nemo("stack", "import", path, "--remote", "docker://"+repository+":{{ .Version }}", "--yes")
		require.NoError(t, err)
		_, err = s.nemo("up")
		require.NoError(t, err)
	}
	held := func(image string) map[string]bool {
		t.Helper()
		found := references(t, machines, repository)
		return map[string]bool{machines[0].name: slices.Contains(found[machines[0].name], image), machines[1].name: slices.Contains(found[machines[1].name], image)}
	}
	both := map[string]bool{machines[0].name: true, machines[1].name: true}
	neither := map[string]bool{machines[0].name: false, machines[1].name: false}
	volumesOnBoth := func() {
		t.Helper()
		found := volumes(t, machines, s.name)
		assert.NotEmpty(t, found[machines[0].name], "the volume on the manager")
		assert.Equal(t, found[machines[0].name], found[machines[1].name], "and on the worker")
	}

	up("0.0.1")
	first := s.serviceImage(repository)
	assert.Equal(t, both, held(first), "each machine pulled the image of the version")
	volumesOnBoth()

	_, err := s.nemo("down")
	require.NoError(t, err)
	assert.Equal(t, both, held(first), "down keeps the images of the version")
	volumesOnBoth()

	up("0.0.2")
	second := s.serviceImage(repository)
	require.NotEqual(t, first, second)
	assert.Equal(t, both, held(second))
	assert.Equal(t, neither, held(first), "the former version's image is gone from both machines")

	_, err = s.nemo("down", "--purge")
	require.NoError(t, err)
	assert.Equal(t, neither, held(second), "a purge removes the images from both machines")
	found := volumes(t, machines, s.name)
	assert.Empty(t, found[machines[0].name], "and the volumes, on the manager")
	assert.Empty(t, found[machines[1].name], "and on the worker")
}

// serviceImage is the image the stack's service runs, as repository@digest.
func (s *stack) serviceImage(repository string) string {
	s.t.Helper()
	services, err := s.api.ServiceList(s.t.Context(), client.ServiceListOptions{Filters: s.byStack()})
	require.NoError(s.t, err)
	require.Len(s.t, services.Items, 1)
	image := services.Items[0].Spec.TaskTemplate.ContainerSpec.Image
	at := strings.LastIndex(image, "@")
	require.Positive(s.t, at, "the service runs %s, by its digest", image)
	return repository + image[at:]
}
