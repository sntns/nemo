// Package registry runs a registry of images in a container, for the integration tests.
package registry

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"
)

// Image is the image of the registry. The Docker that runs it has to have it.
const Image = "registry:3"

// The login of a private registry.
const (
	User     = "shop"
	Password = "s3cr3t-of-shop"
	// passwordFile is what htpasswd -nbB gives for that user.
	passwordFile = "shop:$2y$05$Eih.5rwsuwJUfOfy7qzF3.FAX3Qw5zipHJiPk09oXEgNzEBbU5TEm\n"
)

// Options is the registry to run.
type Options struct {
	// Port is the port that the Docker publishes: one of the Ports of a daemon, so that this
	// machine reaches it too.
	Port string
	// IsPrivate is true for a registry that asks for the login of User.
	IsPrivate bool
}

// Registry is a registry that runs.
type Registry struct {
	// Host is its name for its Docker and for this machine: 127.0.0.1:PORT, that both
	// reach without TLS.
	Host string

	dockerClient client.APIClient
	containerID  string
}

// Start starts an empty registry, and waits until it answers.
func Start(ctx context.Context, dockerClient client.APIClient, options Options) (*Registry, error) {
	registry := &Registry{
		Host:         "127.0.0.1:" + options.Port,
		dockerClient: dockerClient,
	}
	if err := registry.start(ctx, options); err != nil {
		return nil, errors.Join(fmt.Errorf("starting a registry for the tests: %w", err), registry.Stop())
	}
	return registry, nil
}

func (registry *Registry) start(ctx context.Context, options Options) error {
	variables := []string{"OTEL_TRACES_EXPORTER=none"}
	if options.IsPrivate {
		variables = append(variables,
			"REGISTRY_AUTH=htpasswd",
			"REGISTRY_AUTH_HTPASSWD_REALM=shop",
			"REGISTRY_AUTH_HTPASSWD_PATH=/htpasswd",
		)
	}
	createdContainer, err := registry.dockerClient.ContainerCreate(ctx, client.ContainerCreateOptions{
		Config: &container.Config{
			Image: Image,
			Env:   variables,
		},
		HostConfig: &container.HostConfig{
			PortBindings: network.PortMap{
				network.MustParsePort("5000/tcp"): {{HostPort: options.Port}},
			},
		},
	})
	if err != nil {
		return err
	}
	registry.containerID = createdContainer.ID
	if err := registry.copyPasswordFile(ctx); err != nil {
		return err
	}
	if _, err := registry.dockerClient.ContainerStart(ctx, registry.containerID, client.ContainerStartOptions{}); err != nil {
		return err
	}

	httpClient := &http.Client{Timeout: 5 * time.Second}
	deadline := time.Now().Add(20 * time.Second)
	for {
		response, err := httpClient.Get("http://" + registry.Host + "/v2/")
		if err == nil {
			_ = response.Body.Close()
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("it does not answer: %w", err)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func (registry *Registry) copyPasswordFile(ctx context.Context) error {
	var archiveContent bytes.Buffer
	archive := tar.NewWriter(&archiveContent)
	header := &tar.Header{
		Name: "htpasswd",
		Mode: 0o644,
		Size: int64(len(passwordFile)),
	}
	if err := archive.WriteHeader(header); err != nil {
		return err
	}
	if _, err := io.WriteString(archive, passwordFile); err != nil {
		return err
	}
	if err := archive.Close(); err != nil {
		return err
	}
	_, err := registry.dockerClient.CopyToContainer(ctx, registry.containerID, client.CopyToContainerOptions{
		DestinationPath: "/",
		Content:         &archiveContent,
	})
	return err
}

// Stop removes the registry, with its images.
func (registry *Registry) Stop() error {
	if registry.containerID == "" {
		return nil
	}
	_, err := registry.dockerClient.ContainerRemove(context.Background(), registry.containerID, client.ContainerRemoveOptions{
		Force:         true,
		RemoveVolumes: true,
	})
	return err
}
