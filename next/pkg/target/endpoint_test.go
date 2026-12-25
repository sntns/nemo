package target_test

import (
	"fmt"
	"maps"
	"strings"
	"testing"

	"github.com/sntns/nemo/next/pkg/target"
)

// Only a tcp:// host can be reached from elsewhere.
func TestNewDockerAccess(t *testing.T) {
	tests := []struct {
		name                string
		endpoint            target.Endpoint
		expectedEnvironment map[string]string
		expectedSocket      string
		expectedFileCount   int
	}{
		{
			name:           "the local Docker",
			expectedSocket: target.DockerSocket,
		},
		{
			name: "a rootless Docker",
			endpoint: target.Endpoint{
				Host:   "unix:///run/user/1000/docker.sock",
				Socket: "/run/user/1000/docker.sock",
			},
			expectedSocket: "/run/user/1000/docker.sock",
		},
		{
			name:           "a Docker socket nemo reaches elsewhere",
			endpoint:       target.Endpoint{Host: "unix:///Users/me/.docker/run/docker.sock"},
			expectedSocket: target.DockerSocket,
		},
		{
			name:           "a machine by ssh",
			endpoint:       target.Endpoint{Host: "ssh://core@vm1"},
			expectedSocket: target.DockerSocket,
		},
		{
			name:                "a host",
			endpoint:            target.Endpoint{Host: "tcp://vm1:2375"},
			expectedEnvironment: map[string]string{"DOCKER_HOST": "tcp://vm1:2375"},
			expectedSocket:      target.DockerSocket,
		},
		{
			name: "a host with TLS, which it verifies",
			endpoint: target.Endpoint{
				Host: "tcp://vm1:2376",
				CA:   []byte("ca"),
				Cert: []byte("cert"),
				Key:  []byte("key"),
			},
			expectedEnvironment: map[string]string{
				"DOCKER_HOST":       "tcp://vm1:2376",
				"DOCKER_TLS_VERIFY": "1",
				"DOCKER_CERT_PATH":  target.CertificatesPath,
			},
			expectedSocket:    target.DockerSocket,
			expectedFileCount: 3,
		},
		{
			name: "a context's skip-tls-verify",
			endpoint: target.Endpoint{
				Host:          "tcp://vm1:2376",
				CA:            []byte("ca"),
				Cert:          []byte("cert"),
				Key:           []byte("key"),
				SkipTLSVerify: true,
			},
			expectedEnvironment: map[string]string{
				"DOCKER_HOST":      "tcp://vm1:2376",
				"DOCKER_CERT_PATH": target.CertificatesPath,
			},
			expectedSocket:    target.DockerSocket,
			expectedFileCount: 3,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			access := target.NewDockerAccess(tc.endpoint)
			if !maps.Equal(access.Environment, tc.expectedEnvironment) {
				t.Errorf("expected the environment %v, got %v", tc.expectedEnvironment, access.Environment)
			}
			if access.Socket != tc.expectedSocket {
				t.Errorf("expected the socket %s, got %s", tc.expectedSocket, access.Socket)
			}
			if len(access.Files) != tc.expectedFileCount {
				t.Errorf("expected %d files, got %d", tc.expectedFileCount, len(access.Files))
			}
		})
	}
}

// Neither an endpoint nor an access that is printed shows its key.
func TestEndpointString(t *testing.T) {
	endpoint := target.Endpoint{
		Host: "tcp://vm1:2376",
		CA:   []byte("ca"),
		Cert: []byte("cert"),
		Key:  []byte("s3cret"),
	}
	access := target.NewDockerAccess(endpoint)
	printedTexts := []string{
		fmt.Sprint(endpoint),
		fmt.Sprintf("%+v", endpoint),
		fmt.Sprintf("%#v", endpoint),
		fmt.Sprintf("%#v", access),
	}
	for _, printedText := range printedTexts {
		// As a text, and as bytes in decimal and in hexadecimal.
		for _, key := range []string{"s3cret", "115 51 99", "0x73, 0x33"} {
			if strings.Contains(printedText, key) {
				t.Errorf("expected no key, got %s", printedText)
			}
		}
	}
}
