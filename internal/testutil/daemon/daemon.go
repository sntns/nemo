// Package daemon runs a Docker in a container, for the integration tests of one package.
// They can then use any name and port, and never see what the Docker of this machine has.
// A TestMain starts it, and stops it after the last test:
//
//	testDaemon, err := daemon.Start(ctx, daemon.Options{Images: []string{"busybox:1.37"}})
//	...
//	defer testDaemon.Stop()
package daemon

import (
	"archive/tar"
	"context"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"

	"github.com/sntns/nemo/internal/dockerhost"
	"github.com/sntns/nemo/internal/testutil"
	"github.com/sntns/nemo/pkg/errdefs"
	"github.com/sntns/nemo/pkg/target"
)

const (
	dockerImage = "docker:29-dind"

	// certificatesFolder is where this image writes the certificate of a client.
	certificatesFolder = "/certs/client"

	// startTimeout does not count the pull of the images.
	startTimeout = 2 * time.Minute
)

// Options is what the tests need of their Docker.
type Options struct {
	// Images are the images that the Docker has. The Docker of this machine pulls those that
	// it does not have, and gives them.
	Images []string
	// PortCount is the number of Ports.
	PortCount int
}

// Daemon is a Docker in a container.
type Daemon struct {
	// Client is a client of this Docker.
	Client client.APIClient
	// Ports are ports that a container of this Docker can publish. localhost:PORT then
	// reaches the container from this Docker and from this machine alike, so that a registry
	// has one name for both.
	Ports []string

	localClient client.APIClient
	containerID string
	// address is that of the container, for the other Dockers of the tests.
	address string
	// certificatesPath is a folder of this machine, with ca.pem, cert.pem and key.pem.
	certificatesPath string
	endpoint         target.Endpoint
}

// Start starts a Docker, and waits until it answers.
func Start(ctx context.Context, options Options) (*Daemon, error) {
	localClient, err := testutil.NewLocalDockerClient()
	if err != nil {
		return nil, err
	}
	daemon := &Daemon{localClient: localClient}
	if err := daemon.start(ctx, options); err != nil {
		return nil, errors.Join(fmt.Errorf("starting a Docker for the tests: %w", err), daemon.Stop())
	}
	return daemon, nil
}

func (daemon *Daemon) start(ctx context.Context, options Options) error {
	for _, image := range append([]string{dockerImage}, options.Images...) {
		if err := testutil.PullMissingImage(ctx, daemon.localClient, image); err != nil {
			return err
		}
	}

	ctx, cancel := context.WithTimeout(ctx, startTimeout)
	defer cancel()
	if err := daemon.runContainer(ctx, options.PortCount); err != nil {
		return err
	}
	if err := daemon.waitUntilReady(ctx); err != nil {
		return err
	}
	for _, image := range options.Images {
		if err := testutil.CopyImage(ctx, daemon.localClient, daemon.Client, image); err != nil {
			return err
		}
	}
	return nil
}

// runContainer starts the container, with TLS, and publishes its API on a port of localhost.
func (daemon *Daemon) runContainer(ctx context.Context, portCount int) error {
	localhost := netip.MustParseAddr("127.0.0.1")
	portBindings := network.PortMap{
		network.MustParsePort("2376/tcp"): {{HostIP: localhost}},
	}
	for range portCount {
		port, err := testutil.FindFreePort()
		if err != nil {
			return err
		}
		daemon.Ports = append(daemon.Ports, port)
		portBindings[network.MustParsePort(port+"/tcp")] = []network.PortBinding{{HostIP: localhost, HostPort: port}}
	}

	createdContainer, err := daemon.localClient.ContainerCreate(ctx, client.ContainerCreateOptions{
		Config: &container.Config{
			Image:      dockerImage,
			Entrypoint: []string{"timeout", testutil.MaxContainerSeconds, "dockerd-entrypoint.sh"},
			Labels:     map[string]string{"io.nemo.test": "daemon"},
		},
		HostConfig: &container.HostConfig{
			Privileged:   true,
			AutoRemove:   true,
			PortBindings: portBindings,
		},
	})
	if err != nil {
		return err
	}
	daemon.containerID = createdContainer.ID
	_, err = daemon.localClient.ContainerStart(ctx, daemon.containerID, client.ContainerStartOptions{})
	return err
}

// waitUntilReady waits for the certificates, then for the API. The error of a Docker that is
// not ready has what it printed.
func (daemon *Daemon) waitUntilReady(ctx context.Context) error {
	for {
		err := daemon.connect(ctx)
		if err == nil {
			return nil
		}
		if errdefs.IsNotFound(err) && !daemon.exists(ctx) {
			return fmt.Errorf("the Docker ended as soon as it started, and docker run --rm --privileged %s says why", dockerImage)
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("the Docker does not answer: %w\n%s", err, daemon.readLogs())
		case <-time.After(200 * time.Millisecond):
		}
	}
}

// exists reports whether Docker still has the container, which removes itself when it ends.
func (daemon *Daemon) exists(ctx context.Context) bool {
	_, err := daemon.localClient.ContainerInspect(ctx, daemon.containerID, client.ContainerInspectOptions{})
	return !errdefs.IsNotFound(err)
}

func (daemon *Daemon) connect(ctx context.Context) error {
	inspectedContainer, err := daemon.localClient.ContainerInspect(ctx, daemon.containerID, client.ContainerInspectOptions{})
	if err != nil {
		return err
	}
	networkSettings := inspectedContainer.Container.NetworkSettings
	publishedPorts := networkSettings.Ports[network.MustParsePort("2376/tcp")]
	if len(publishedPorts) == 0 {
		return errors.New("its port is not published")
	}
	for _, endpointSettings := range networkSettings.Networks {
		daemon.address = endpointSettings.IPAddress.String()
	}

	if daemon.certificatesPath == "" {
		daemon.certificatesPath, err = os.MkdirTemp("", "nemo-test-certificates")
		if err != nil {
			return err
		}
	}
	if err := daemon.copyCertificates(ctx); err != nil {
		return err
	}
	daemon.endpoint = target.Endpoint{Host: "tcp://127.0.0.1:" + publishedPorts[0].HostPort}
	for fileName, content := range map[string]*[]byte{
		"ca.pem":   &daemon.endpoint.CA,
		"cert.pem": &daemon.endpoint.Cert,
		"key.pem":  &daemon.endpoint.Key,
	} {
		*content, err = os.ReadFile(filepath.Join(daemon.certificatesPath, fileName))
		if err != nil {
			return err
		}
	}

	daemonClient, err := dockerhost.NewClient(daemon.endpoint)
	if err != nil {
		return err
	}
	if _, err := daemonClient.Ping(ctx, client.PingOptions{}); err != nil {
		_ = daemonClient.Close()
		return err
	}
	daemon.Client = daemonClient
	return nil
}

// copyCertificates writes the certificate of a client in certificatesPath.
func (daemon *Daemon) copyCertificates(ctx context.Context) error {
	for _, fileName := range []string{"ca.pem", "cert.pem", "key.pem"} {
		copied, err := daemon.localClient.CopyFromContainer(ctx, daemon.containerID, client.CopyFromContainerOptions{
			SourcePath: certificatesFolder + "/" + fileName,
		})
		if err != nil {
			return err
		}
		content, err := readFirstFile(copied.Content)
		if err != nil {
			return fmt.Errorf("%s: %w", fileName, err)
		}
		if err := os.WriteFile(filepath.Join(daemon.certificatesPath, fileName), content, 0o600); err != nil {
			return err
		}
	}
	return nil
}

// readFirstFile returns the content of the first file of a tar archive, and closes it.
func readFirstFile(archive io.ReadCloser) ([]byte, error) {
	defer func() { _ = archive.Close() }()
	reader := tar.NewReader(archive)
	if _, err := reader.Next(); err != nil {
		return nil, err
	}
	return io.ReadAll(reader)
}

// readLogs returns what the Docker printed, for the error of a Docker that does not start.
func (daemon *Daemon) readLogs() string {
	logs, err := daemon.localClient.ContainerLogs(context.Background(), daemon.containerID, client.ContainerLogsOptions{
		ShowStdout: true,
		ShowStderr: true,
		Tail:       "30",
	})
	if err != nil {
		return err.Error()
	}
	defer func() { _ = logs.Close() }()
	var printed strings.Builder
	if _, err := stdcopy.StdCopy(&printed, &printed, logs); err != nil {
		return err.Error()
	}
	return printed.String()
}

// Stop removes the Docker, with all that it has.
func (daemon *Daemon) Stop() error {
	var stopErrors []error
	if daemon.Client != nil {
		stopErrors = append(stopErrors, daemon.Client.Close())
	}
	if daemon.containerID != "" {
		_, err := daemon.localClient.ContainerRemove(context.Background(), daemon.containerID, client.ContainerRemoveOptions{
			Force:         true,
			RemoveVolumes: true,
		})
		if !errdefs.IsNotFound(err) {
			stopErrors = append(stopErrors, err)
		}
	}
	if daemon.certificatesPath != "" {
		stopErrors = append(stopErrors, os.RemoveAll(daemon.certificatesPath))
	}
	stopErrors = append(stopErrors, daemon.localClient.Close())
	return errors.Join(stopErrors...)
}

// Endpoint returns the address of the Docker, with the certificate of a client.
func (daemon *Daemon) Endpoint() target.Endpoint { return daemon.endpoint }

// EndpointFromContainers is Endpoint for a container of this Docker.
func (daemon *Daemon) EndpointFromContainers() target.Endpoint {
	endpoint := daemon.endpoint
	endpoint.Host = "tcp://" + daemon.address + ":2376"
	return endpoint
}

// SetEnvironment makes this Docker that of the docker command, and of nemo, in this process
// and in those that it starts.
func (daemon *Daemon) SetEnvironment() error {
	return errors.Join(
		os.Setenv("DOCKER_HOST", daemon.endpoint.Host),
		os.Setenv("DOCKER_TLS_VERIFY", "1"),
		os.Setenv("DOCKER_CERT_PATH", daemon.certificatesPath),
	)
}
