// Package dockerhost finds the Docker that the docker command reaches, with
// that command's own code, and gives the logins of a keychain as Docker's API
// takes them.
package dockerhost

import (
	"fmt"

	"github.com/docker/cli/cli/context"
	"github.com/docker/cli/cli/context/docker"
	"github.com/moby/moby/client"

	"github.com/sntns/nemo/next/pkg/target"
)

// NewClient returns a client of the Docker of an endpoint.
func NewClient(endpoint target.Endpoint) (client.APIClient, error) {
	resolvedEndpoint, err := ResolveEndpoint(endpoint)
	if err != nil {
		return nil, err
	}

	dockerEndpoint := docker.Endpoint{
		EndpointMeta: docker.EndpointMeta{
			Host:          resolvedEndpoint.Host,
			SkipTLSVerify: resolvedEndpoint.SkipTLSVerify,
		},
	}
	if len(resolvedEndpoint.CA) > 0 || len(resolvedEndpoint.Cert) > 0 || len(resolvedEndpoint.Key) > 0 {
		dockerEndpoint.TLSData = &context.TLSData{
			CA:   resolvedEndpoint.CA,
			Cert: resolvedEndpoint.Cert,
			Key:  resolvedEndpoint.Key,
		}
	}
	clientOptions, err := dockerEndpoint.ClientOpts()
	if err != nil {
		return nil, fmt.Errorf("%s: %w", DescribeEndpoint(endpoint), err)
	}
	apiClient, err := client.New(clientOptions...)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", DescribeEndpoint(endpoint), err)
	}
	return apiClient, nil
}
