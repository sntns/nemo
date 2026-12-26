// Package dockerclient connects gill to the Docker Engine of the target. The
// Deployers of compose and of swarm both use it. client.FromEnv cannot do it: nemo
// gives an empty file for a TLS file that the target does not have, and
// client.FromEnv refuses an empty file.
package dockerclient

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"

	"github.com/docker/go-connections/tlsconfig"
	"github.com/moby/moby/client"

	"github.com/sntns/nemo/next/pkg/docker"
)

// ConnectToTarget connects to the Docker Engine of the target. It reads the same
// environment as the docker command: DOCKER_HOST, DOCKER_CERT_PATH and
// DOCKER_TLS_VERIFY. Without them, it uses the socket of Docker.
func ConnectToTarget(ctx context.Context) (*docker.Client, error) {
	options := []client.Opt{}
	certificateFolder := os.Getenv(client.EnvOverrideCertPath)
	if certificateFolder != "" {
		// As client.FromEnv does, verify the certificate of the Docker Engine only
		// if DOCKER_TLS_VERIFY is set.
		tlsConfig, err := tlsconfig.Client(tlsconfig.Options{
			CAFile:             findTLSFile(certificateFolder, "ca.pem"),
			CertFile:           findTLSFile(certificateFolder, "cert.pem"),
			KeyFile:            findTLSFile(certificateFolder, "key.pem"),
			InsecureSkipVerify: os.Getenv(client.EnvTLSVerify) == "",
		})
		if err != nil {
			return nil, fmt.Errorf("reading the TLS files of the target: %w", err)
		}
		options = append(options, client.WithHTTPClient(&http.Client{
			Transport:     &http.Transport{TLSClientConfig: tlsConfig},
			CheckRedirect: client.CheckRedirect,
		}))
	}
	// The order matters: the option of the host changes the transport of the HTTP
	// client, so it comes after the option that sets this client.
	options = append(options, client.WithHostFromEnv(), client.WithAPIVersionFromEnv())

	apiClient, err := client.New(options...)
	if err != nil {
		return nil, fmt.Errorf("cannot connect to the Docker of the target: %w", err)
	}
	if _, err := apiClient.Ping(ctx, client.PingOptions{}); err != nil {
		_ = apiClient.Close() //nolint:errcheck // the error of the ping matters more
		return nil, fmt.Errorf("cannot connect to the Docker of the target: %w", err)
	}
	return docker.New(apiClient), nil
}

// findTLSFile returns the path of a TLS file, or an empty string if the file is
// missing or empty.
func findTLSFile(folder, fileName string) string {
	path := filepath.Join(folder, fileName)
	fileInfo, err := os.Stat(path)
	if err != nil || fileInfo.Size() == 0 {
		return ""
	}
	return path
}
