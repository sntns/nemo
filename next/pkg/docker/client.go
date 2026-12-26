// Package docker is a client of a Docker Engine, for its containers, its images,
// its networks and its volumes. What only a Swarm has is not here. It also converts the settings of a
// compose service that Compose and Swarm write alike.
package docker

import (
	"context"
	"fmt"

	"github.com/moby/moby/api/types/system"
	"github.com/moby/moby/client"
)

// Client calls a Docker Engine. Its errors name the object that they are about.
type Client struct {
	api client.APIClient
}

// New returns a Client that uses this connection.
func New(api client.APIClient) *Client {
	return &Client{api: api}
}

// Connect connects to the Docker Engine of the environment: DOCKER_HOST with its
// TLS files, or the default socket.
func Connect(ctx context.Context) (*Client, error) {
	api, err := client.New(client.FromEnv)
	if err != nil {
		return nil, fmt.Errorf("cannot connect to Docker: %w", err)
	}
	if _, err := api.Ping(ctx, client.PingOptions{}); err != nil {
		_ = api.Close() //nolint:errcheck // the error of Ping matters more
		return nil, fmt.Errorf("cannot connect to Docker: mount the Docker socket or set DOCKER_HOST: %w", err)
	}
	return &Client{api: api}, nil
}

// API returns the connection itself, for the calls that this package does not
// have.
func (c *Client) API() client.APIClient {
	return c.api
}

// Close closes the connection.
func (c *Client) Close() error {
	return c.api.Close()
}

// Info describes the Docker Engine.
func (c *Client) Info(ctx context.Context) (system.Info, error) {
	infoResult, err := c.api.Info(ctx, client.InfoOptions{})
	if err != nil {
		return system.Info{}, fmt.Errorf("reading the information of the Docker Engine: %w", err)
	}
	return infoResult.Info, nil
}
