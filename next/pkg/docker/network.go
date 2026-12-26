package docker

import (
	"context"
	"fmt"

	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"
)

// NetworkSpec is a network to create.
type NetworkSpec struct {
	Name    string
	Options client.NetworkCreateOptions
}

// NetworkCreate creates a network.
func (c *Client) NetworkCreate(ctx context.Context, spec NetworkSpec) error {
	if _, err := c.api.NetworkCreate(ctx, spec.Name, spec.Options); err != nil {
		return fmt.Errorf("creating network %s: %w", spec.Name, err)
	}
	return nil
}

// NetworkFind returns the network that has this name, or nil.
func (c *Client) NetworkFind(ctx context.Context, name string) (*network.Summary, error) {
	listResult, err := c.api.NetworkList(ctx, client.NetworkListOptions{
		Filters: client.Filters{}.Add("name", name),
	})
	if err != nil {
		return nil, fmt.Errorf("listing networks: %w", err)
	}
	// Docker returns every network whose name contains the one it is asked for.
	for i := range listResult.Items {
		if listResult.Items[i].Name == name {
			return &listResult.Items[i], nil
		}
	}
	return nil, nil
}

// NetworkList returns the networks that the filters select.
func (c *Client) NetworkList(ctx context.Context, filters client.Filters) ([]network.Summary, error) {
	listResult, err := c.api.NetworkList(ctx, client.NetworkListOptions{Filters: filters})
	if err != nil {
		return nil, fmt.Errorf("listing networks: %w", err)
	}
	return listResult.Items, nil
}

// NetworkRemove removes a network. A network that does not exist any more is
// not an error.
func (c *Client) NetworkRemove(ctx context.Context, existingNetwork *network.Summary) error {
	_, err := c.api.NetworkRemove(ctx, existingNetwork.ID, client.NetworkRemoveOptions{})
	if err != nil && !IsNotFound(err) {
		return fmt.Errorf("removing network %s: %w", existingNetwork.Name, err)
	}
	return nil
}
