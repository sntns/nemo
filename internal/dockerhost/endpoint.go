package dockerhost

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/docker/cli/cli/config"
	"github.com/docker/cli/cli/context"
	"github.com/docker/cli/cli/context/docker"
	"github.com/docker/cli/cli/context/store"
	"github.com/docker/cli/cli/flags"
	"github.com/docker/cli/opts"
	"github.com/docker/go-connections/tlsconfig"
	"github.com/moby/moby/client"
	"github.com/spf13/pflag"

	"github.com/sntns/nemo/pkg/target"
)

const defaultContextName = "default"

// ResolveEndpoint returns the endpoint with the address of its Docker. The address
// is the first of these: the host of the endpoint, its socket if it has no docker
// context, its docker context, DOCKER_HOST, DOCKER_CONTEXT, the context that docker
// context use chose.
func ResolveEndpoint(endpoint target.Endpoint) (target.Endpoint, error) {
	if endpoint.Host != "" {
		return endpoint, nil
	}
	if endpoint.Context == "" && endpoint.Socket != "" {
		endpoint.Host = "unix://" + endpoint.Socket
		return endpoint, nil
	}

	contextName, err := findContextName(endpoint)
	if err != nil {
		return target.Endpoint{}, err
	}
	var dockerEndpoint docker.Endpoint
	if contextName == defaultContextName {
		dockerEndpoint, err = readDefaultEndpoint()
	} else {
		dockerEndpoint, err = readContextEndpoint(contextName)
	}
	if err != nil {
		return target.Endpoint{}, err
	}

	endpoint.Context = ""
	endpoint.Host = dockerEndpoint.Host
	endpoint.SkipTLSVerify = dockerEndpoint.SkipTLSVerify
	if contextName == defaultContextName && len(endpoint.CA) > 0 {
		// The server is checked against the CA of the manifest, whatever DOCKER_TLS
		// says.
		endpoint.SkipTLSVerify = false
	}
	hasOwnTLS := len(endpoint.CA) > 0 || len(endpoint.Cert) > 0 || len(endpoint.Key) > 0
	if !hasOwnTLS && dockerEndpoint.TLSData != nil {
		endpoint.CA = dockerEndpoint.TLSData.CA
		endpoint.Cert = dockerEndpoint.TLSData.Cert
		endpoint.Key = dockerEndpoint.TLSData.Key
	}
	return endpoint, nil
}

// ReadAddress returns the address of an endpoint: a host, or a docker context. The
// context "default" gives its host, because it follows DOCKER_HOST.
func ReadAddress(endpoint target.Endpoint) (target.Address, error) {
	isInEndpoint := endpoint.Host != "" || (endpoint.Context == "" && endpoint.Socket != "")
	if !isInEndpoint {
		contextName, err := findContextName(endpoint)
		if err != nil {
			return target.Address{}, err
		}
		if contextName != defaultContextName {
			return target.Address{Context: contextName}, nil
		}
	}
	resolvedEndpoint, err := ResolveEndpoint(endpoint)
	if err != nil {
		return target.Address{}, err
	}
	return target.Address{Host: resolvedEndpoint.Host}, nil
}

// DescribeEndpoint returns what a person calls the Docker of an endpoint: its
// address, or its docker context.
func DescribeEndpoint(endpoint target.Endpoint) string {
	if endpoint.Host != "" {
		return endpoint.Host
	}
	if endpoint.Context == "" && endpoint.Socket != "" {
		return "unix://" + endpoint.Socket
	}
	environmentHost := os.Getenv("DOCKER_HOST")
	if endpoint.Context == "" && environmentHost != "" {
		return environmentHost
	}
	contextName, err := findContextName(endpoint)
	if err != nil {
		// Connecting to it gives the error.
		return ""
	}
	return "docker context " + contextName
}

// findContextName returns the docker context of an endpoint that has no address,
// as the docker command chooses it.
func findContextName(endpoint target.Endpoint) (string, error) {
	if endpoint.Context != "" {
		return endpoint.Context, nil
	}
	if os.Getenv("DOCKER_HOST") != "" {
		return defaultContextName, nil
	}
	environmentContext := os.Getenv("DOCKER_CONTEXT")
	if environmentContext != "" {
		return environmentContext, nil
	}
	configuration, err := config.Load("")
	if err != nil {
		return "", err
	}
	if configuration.CurrentContext != "" {
		return configuration.CurrentContext, nil
	}
	return defaultContextName, nil
}

// readDefaultEndpoint returns the endpoint of the default docker context, which is
// that of the variables DOCKER_HOST, DOCKER_TLS_VERIFY, DOCKER_TLS and
// DOCKER_CERT_PATH. It is what resolveDefaultDockerEndpoint does in
// docker/cli/cli/command, which is not exported.
func readDefaultEndpoint() (docker.Endpoint, error) {
	certificateFolder := os.Getenv(client.EnvOverrideCertPath)
	if certificateFolder == "" {
		certificateFolder = config.Dir()
	}
	options := flags.ClientOptions{
		TLS:       os.Getenv(flags.EnvEnableTLS) != "",
		TLSVerify: os.Getenv(client.EnvTLSVerify) != "",
		TLSOptions: &tlsconfig.Options{
			CAFile:   filepath.Join(certificateFolder, flags.DefaultCaFile),
			CertFile: filepath.Join(certificateFolder, flags.DefaultCertFile),
			KeyFile:  filepath.Join(certificateFolder, flags.DefaultKeyFile),
		},
	}
	// SetDefaultOptions removes TLSOptions if neither variable asks for TLS, and
	// removes the files of the client certificate if they do not exist.
	options.SetDefaultOptions(&pflag.FlagSet{})

	hasTLS := options.TLSOptions != nil
	host, err := opts.ParseHost(hasTLS, os.Getenv(client.EnvOverrideHost))
	if err != nil {
		return docker.Endpoint{}, fmt.Errorf("reading DOCKER_HOST: %w", err)
	}
	dockerEndpoint := docker.Endpoint{
		EndpointMeta: docker.EndpointMeta{Host: host},
	}
	if !hasTLS {
		return dockerEndpoint, nil
	}

	tlsData, err := context.TLSDataFromFiles(options.TLSOptions.CAFile, options.TLSOptions.CertFile, options.TLSOptions.KeyFile)
	if err != nil {
		return docker.Endpoint{}, fmt.Errorf("DOCKER_TLS_VERIFY or DOCKER_TLS is set, but a TLS file cannot be read: %w. Set DOCKER_CERT_PATH to the folder of ca.pem", err)
	}
	dockerEndpoint.SkipTLSVerify = options.TLSOptions.InsecureSkipVerify
	dockerEndpoint.TLSData = tlsData
	return dockerEndpoint, nil
}

// readContextEndpoint returns the docker context that docker context create stored.
func readContextEndpoint(contextName string) (docker.Endpoint, error) {
	endpointType := store.EndpointTypeGetter(docker.DockerEndpoint, func() any { return &docker.EndpointMeta{} })
	contextStore := store.New(config.ContextStoreDir(), store.NewConfig(nil, endpointType))
	contextMetadata, err := contextStore.GetMetadata(contextName)
	if err != nil {
		return docker.Endpoint{}, fmt.Errorf("docker context %s: %w", contextName, err)
	}
	endpointMetadata, err := docker.EndpointFromContext(contextMetadata)
	if err != nil {
		return docker.Endpoint{}, fmt.Errorf("docker context %s: %w", contextName, err)
	}
	if endpointMetadata.Host == "" {
		return docker.Endpoint{}, fmt.Errorf("docker context %s has no Docker host", contextName)
	}
	dockerEndpoint, err := docker.WithTLSData(contextStore, contextName, endpointMetadata)
	if err != nil {
		return docker.Endpoint{}, fmt.Errorf("docker context %s: %w", contextName, err)
	}
	return dockerEndpoint, nil
}
