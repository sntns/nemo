//go:build integration

package swarm

import (
	"context"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/compose-spec/compose-go/v2/loader"
	"github.com/compose-spec/compose-go/v2/types"
	"github.com/moby/moby/api/types/swarm"
	"github.com/moby/moby/client"

	"github.com/sntns/nemo/next/pkg/installer"
	"github.com/sntns/nemo/next/pkg/status"
)

// everyFieldYAML is a project that has every field that Swarm takes. ARCHITECTURE stands for
// that of this machine.
const everyFieldYAML = `
services:
  whole:
    image: busybox:1.37
    entrypoint: ["sh", "-c"]
    command: ["exec sleep 3600"]
    environment: {COLOR: blue, EMPTY: ""}
    working_dir: /tmp
    user: "1000:1000"
    hostname: webhost
    labels: {bench.container: "yes"}
    stop_signal: SIGINT
    stop_grace_period: 1s
    read_only: true
    tty: true
    stdin_open: true
    init: true
    cap_add: [NET_ADMIN]
    cap_drop: [MKNOD]
    sysctls: {net.ipv4.ip_unprivileged_port_start: "0"}
    ulimits: {nofile: {soft: 1024, hard: 2048}}
    group_add: ["100"]
    extra_hosts: ["db.local=10.0.0.9"]
    dns: [1.1.1.1]
    dns_search: [example.internal]
    dns_opt: ["ndots:2"]
    tmpfs: [/run/cache]
    ports:
      - "80"
      - {target: 81, protocol: udp}
      - {target: 82, mode: host}
    networks:
      default: {aliases: [front], driver_opts: {com.docker.network.endpoint.ifname: eth9}}
      back:
    volumes:
      - data:/data
      - {type: volume, source: data, target: /ro, read_only: true, volume: {nocopy: true}}
      - {type: bind, source: /etc, target: /host, read_only: true}
      - {type: tmpfs, target: /scratch, tmpfs: {size: 1048576}}
    configs: [{source: motd, target: /motd, mode: 0440}]
    secrets: [password]
    healthcheck:
      test: ["CMD", "true"]
      interval: 1s
      timeout: 1s
      retries: 3
      start_period: 1s
    logging: {driver: json-file, options: {max-size: 1m}}
    deploy:
      replicas: 2
      labels: {bench.service: "yes"}
      placement:
        constraints: [node.role == manager]
        preferences: [{spread: node.labels.zone}]
        max_replicas_per_node: 2
      resources:
        limits: {cpus: "0.5", memory: 64M, pids: 100}
        reservations: {cpus: "0.1", memory: 16M}
      restart_policy:
        condition: on-failure
        delay: 3s
        max_attempts: 4
        window: 20s
      update_config:
        parallelism: 2
        delay: 1s
        failure_action: rollback
        monitor: 1s
        max_failure_ratio: 0.5
        order: stop-first
      rollback_config: {parallelism: 1, order: stop-first}
  bare:
    image: busybox:1.37
    command: ["sleep", "3600"]
    stop_grace_period: 1s
  everywhere:
    image: busybox:1.37
    command: ["sleep", "3600"]
    stop_grace_period: 1s
    platform: linux/ARCHITECTURE
    deploy: {mode: global, endpoint_mode: dnsrr}
  outside:
    image: busybox:1.37
    command: ["sleep", "3600"]
    stop_grace_period: 1s
    networks: [host]
  once:
    image: busybox:1.37
    command: ["true"]
    deploy: {mode: replicated-job}
networks:
  default:
  back: {driver: overlay, internal: true}
  host: {external: true, name: host}
volumes: {data: {driver: local, labels: {kept: "yes"}}}
configs: {motd: {content: hello}}
secrets: {password: {file: password}}
`

// installEveryField installs the project until the test ends.
func installEveryField(t *testing.T) (*Deployer, *installer.Project) {
	t.Helper()
	composeYAML := strings.Replace(everyFieldYAML, "ARCHITECTURE", runtime.GOARCH, 1)
	composeProject, err := loader.LoadWithContext(
		t.Context(),
		types.ConfigDetails{
			WorkingDir: "/cnab/app",
			ConfigFiles: []types.ConfigFile{
				{Filename: "compose.yaml", Content: []byte(composeYAML)},
			},
		},
		func(options *loader.Options) { options.SetProjectName("nxdrift", true) },
	)
	if err != nil {
		t.Fatal(err)
	}
	password := composeProject.Secrets["password"]
	password.Content = "hunter2"
	password.File = ""
	composeProject.Secrets["password"] = password
	project := &installer.Project{
		Installation: installer.Installation{
			Stack:  "nxdrift",
			Name:   "web",
			Bundle: "web",
		},
		Compose:       composeProject,
		ServiceLevels: [][]string{composeProject.ServiceNames()},
	}

	openedDeployer, err := Open(t.Context(), installer.Config{})
	if err != nil {
		t.Fatal(err)
	}
	deployer := openedDeployer.(*Deployer)
	if err := deployer.Validate(project); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = deployer.Uninstall(context.Background(), project)
		_, _ = deployer.dockerClient.API().VolumeRemove(context.Background(), "nxdrift_data", client.VolumeRemoveOptions{})
	})
	if err := deployer.Install(t.Context(), project); err != nil {
		t.Fatal(err)
	}
	checkProjectReady(t, deployer, project)
	return deployer, project
}

func checkProjectReady(t *testing.T, deployer *Deployer, project *installer.Project) {
	t.Helper()
	report, err := deployer.Status(t.Context(), project)
	if err != nil {
		t.Fatal(err)
	}
	if report.Status != status.Ready {
		t.Errorf("expected every service to be ready once it is installed, got %+v", report)
	}
}

// getServiceReport returns the status of the service that has every field.
func getServiceReport(t *testing.T, deployer *Deployer, project *installer.Project) status.Report {
	t.Helper()
	report, err := deployer.Status(t.Context(), project)
	if err != nil {
		t.Fatal(err)
	}
	return report.Components["whole"]
}

// changeService changes the service that has every field, as a person does.
func changeService(t *testing.T, deployer *Deployer, project *installer.Project, change func(serviceSpec *swarm.ServiceSpec)) {
	t.Helper()
	var updateError error
	for range serviceUpdateAttempts {
		existingServices, err := deployer.listServicesByName(t.Context(), project)
		if err != nil {
			t.Fatal(err)
		}
		service := existingServices["whole"]
		change(&service.Spec)
		_, updateError = deployer.dockerClient.API().ServiceUpdate(t.Context(), service.ID, client.ServiceUpdateOptions{
			Version: service.Version,
			Spec:    service.Spec,
		})
		if updateError == nil || !strings.Contains(updateError.Error(), outdatedVersionMessage) {
			break
		}
	}
	if updateError != nil {
		t.Fatal(updateError)
	}
}

// Whatever a person changes is said, and an install puts it back.
func TestStatusOfChangedService(t *testing.T) {
	testCases := []struct {
		changedField string
		change       func(serviceSpec *swarm.ServiceSpec)
	}{
		{
			changedField: "image",
			change: func(serviceSpec *swarm.ServiceSpec) {
				serviceSpec.TaskTemplate.ContainerSpec.Image = "busybox:latest"
			},
		},
		{
			changedField: "env",
			change: func(serviceSpec *swarm.ServiceSpec) {
				serviceSpec.TaskTemplate.ContainerSpec.Env = append(serviceSpec.TaskTemplate.ContainerSpec.Env, "DEBUG=1")
			},
		},
		{
			changedField: "labels",
			change: func(serviceSpec *swarm.ServiceSpec) {
				serviceSpec.Labels["bench.service"] = "no"
			},
		},
		{
			changedField: "memorybytes",
			change: func(serviceSpec *swarm.ServiceSpec) {
				serviceSpec.TaskTemplate.Resources.Limits.MemoryBytes *= 2
			},
		},
		{
			changedField: "ports",
			change: func(serviceSpec *swarm.ServiceSpec) {
				serviceSpec.EndpointSpec.Ports = serviceSpec.EndpointSpec.Ports[1:]
			},
		},
		{
			changedField: "constraints",
			change: func(serviceSpec *swarm.ServiceSpec) {
				serviceSpec.TaskTemplate.Placement.Constraints = nil
			},
		},
		{
			changedField: "networks",
			change: func(serviceSpec *swarm.ServiceSpec) {
				serviceSpec.TaskTemplate.Networks = serviceSpec.TaskTemplate.Networks[1:]
			},
		},
		{
			changedField: "replicas",
			change: func(serviceSpec *swarm.ServiceSpec) {
				serviceSpec.Mode.Replicated.Replicas = new(uint64(0))
			},
		},
	}
	deployer, project := installEveryField(t)
	for _, testCase := range testCases {
		t.Run(testCase.changedField, func(t *testing.T) {
			changeService(t, deployer, project, testCase.change)

			expectedReport := status.Report{
				Status:  status.Failed,
				Message: testCase.changedField + " changed outside nemo",
			}
			serviceReport := getServiceReport(t, deployer, project)
			if !reflect.DeepEqual(serviceReport, expectedReport) {
				t.Errorf("expected %+v, got %+v", expectedReport, serviceReport)
			}

			if err := deployer.Install(t.Context(), project); err != nil {
				t.Fatal(err)
			}
			checkProjectReady(t, deployer, project)
		})
	}
}

// Swarm keeps a spec as it is sent, but for the defaults that it writes in. A restart, and
// the order of the networks, are no change.
func TestStatusOfRestartedService(t *testing.T) {
	deployer, project := installEveryField(t)
	changeService(t, deployer, project, func(serviceSpec *swarm.ServiceSpec) {
		serviceSpec.TaskTemplate.ForceUpdate++
		slices.Reverse(serviceSpec.TaskTemplate.Networks)
	})

	serviceReport := getServiceReport(t, deployer, project)
	if serviceReport.Status == status.Failed {
		t.Errorf("expected no change, got %+v", serviceReport)
	}

	if err := deployer.Install(t.Context(), project); err != nil {
		t.Fatal(err)
	}
	checkProjectReady(t, deployer, project)
}
