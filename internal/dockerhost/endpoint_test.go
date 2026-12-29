package dockerhost_test

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/docker/cli/cli/config"
	"github.com/docker/cli/cli/context/docker"
	"github.com/docker/cli/cli/context/store"
	"github.com/moby/moby/client"

	"github.com/sntns/nemo/internal/dockerhost"
	"github.com/sntns/nemo/pkg/target"
)

// nemo reaches the Docker that the docker command of the person reaches.
func TestResolveEndpoint(t *testing.T) {
	for name, test := range map[string]struct {
		endpoint            target.Endpoint
		environment         map[string]string
		currentContext      string
		expectedDescription string
		expectedHost        string
		expectedCA          string
		expectedSkipVerify  bool
		// missingFiles are the TLS files that are not in the folder of the certificates.
		missingFiles string
		// expectedError is empty if the endpoint is found.
		expectedError string
	}{
		"nothing is set": {
			expectedDescription: "docker context default",
			expectedHost:        client.DefaultDockerHost,
		},
		"docker context use": {
			currentContext:      "staging",
			expectedDescription: "docker context staging",
			expectedHost:        "tcp://staging:2376",
			expectedCA:          "staging ca",
		},
		"DOCKER_CONTEXT wins over docker context use": {
			environment:         map[string]string{"DOCKER_CONTEXT": "production"},
			currentContext:      "staging",
			expectedDescription: "docker context production",
			expectedHost:        "ssh://deploy@production",
		},
		"DOCKER_HOST wins over both": {
			environment: map[string]string{
				"DOCKER_CONTEXT": "production",
				"DOCKER_HOST":    "tcp://ci:2375",
			},
			currentContext:      "staging",
			expectedDescription: "tcp://ci:2375",
			expectedHost:        "tcp://ci:2375",
		},
		"DOCKER_HOST with its TLS": {
			environment: map[string]string{
				"DOCKER_HOST":       "tcp://ci:2376",
				"DOCKER_TLS_VERIFY": "1",
				"DOCKER_CERT_PATH":  "certificates",
			},
			expectedDescription: "tcp://ci:2376",
			expectedHost:        "tcp://ci:2376",
			expectedCA:          "ci ca",
		},
		"DOCKER_HOST without a scheme": {
			environment:         map[string]string{"DOCKER_HOST": "ci:2375"},
			expectedDescription: "ci:2375",
			expectedHost:        "tcp://ci:2375",
		},
		"DOCKER_HOST without a port": {
			environment:         map[string]string{"DOCKER_HOST": "tcp://ci"},
			expectedDescription: "tcp://ci",
			expectedHost:        "tcp://ci:2375",
		},
		"DOCKER_HOST with a scheme that does not exist": {
			environment:         map[string]string{"DOCKER_HOST": "ftp://ci"},
			expectedDescription: "ftp://ci",
			expectedError:       "reading DOCKER_HOST: invalid bind address format: ftp://ci",
		},
		"DOCKER_TLS_VERIFY without DOCKER_HOST": {
			environment: map[string]string{
				"DOCKER_TLS_VERIFY": "1",
				"DOCKER_CERT_PATH":  "certificates",
			},
			expectedDescription: "docker context default",
			expectedHost:        "tcp://localhost:2376",
			expectedCA:          "ci ca",
		},
		"DOCKER_TLS_VERIFY with ca.pem alone": {
			environment: map[string]string{
				"DOCKER_HOST":       "tcp://ci:2376",
				"DOCKER_TLS_VERIFY": "1",
				"DOCKER_CERT_PATH":  "certificates",
			},
			missingFiles:        "cert.pem key.pem",
			expectedDescription: "tcp://ci:2376",
			expectedHost:        "tcp://ci:2376",
			expectedCA:          "ci ca",
		},
		"DOCKER_TLS_VERIFY without ca.pem": {
			environment: map[string]string{
				"DOCKER_HOST":       "tcp://ci:2376",
				"DOCKER_TLS_VERIFY": "1",
				"DOCKER_CERT_PATH":  "certificates",
			},
			missingFiles:        "ca.pem",
			expectedDescription: "tcp://ci:2376",
			expectedError:       "DOCKER_TLS_VERIFY or DOCKER_TLS is set, but a TLS file cannot be read: open ",
		},
		"DOCKER_TLS does not verify the server": {
			environment: map[string]string{
				"DOCKER_HOST":      "tcp://ci:2376",
				"DOCKER_TLS":       "1",
				"DOCKER_CERT_PATH": "certificates",
			},
			expectedDescription: "tcp://ci:2376",
			expectedHost:        "tcp://ci:2376",
			expectedCA:          "ci ca",
			expectedSkipVerify:  true,
		},
		"DOCKER_TLS and a CA in the manifest": {
			endpoint: target.Endpoint{CA: []byte("manifest ca")},
			environment: map[string]string{
				"DOCKER_HOST":      "tcp://ci:2376",
				"DOCKER_TLS":       "1",
				"DOCKER_CERT_PATH": "certificates",
			},
			expectedDescription: "tcp://ci:2376",
			expectedHost:        "tcp://ci:2376",
			expectedCA:          "manifest ca",
			expectedSkipVerify:  false,
		},
		"the context of the manifest wins over everything": {
			endpoint:            target.Endpoint{Context: "production"},
			environment:         map[string]string{"DOCKER_HOST": "tcp://ci:2375"},
			currentContext:      "staging",
			expectedDescription: "docker context production",
			expectedHost:        "ssh://deploy@production",
		},
		"the host of the manifest wins over everything": {
			endpoint:            target.Endpoint{Host: "tcp://vm1:2376", CA: []byte("vm1 ca")},
			environment:         map[string]string{"DOCKER_HOST": "tcp://ci:2375"},
			currentContext:      "staging",
			expectedDescription: "tcp://vm1:2376",
			expectedHost:        "tcp://vm1:2376",
			expectedCA:          "vm1 ca",
		},
		"the default context of the manifest": {
			endpoint:            target.Endpoint{Context: "default"},
			currentContext:      "staging",
			expectedDescription: "docker context default",
			expectedHost:        client.DefaultDockerHost,
		},
		"a context of the manifest that does not exist": {
			endpoint:            target.Endpoint{Context: "gone"},
			expectedDescription: "docker context gone",
			expectedError:       "docker context gone: ",
		},
		"docker context use, of a context that does not exist": {
			currentContext:      "gone",
			expectedDescription: "docker context gone",
			expectedError:       "docker context gone: ",
		},
	} {
		t.Run(name, func(t *testing.T) {
			dockerFolder := t.TempDir()
			previousFolder := config.Dir()
			config.SetDir(dockerFolder)
			t.Cleanup(func() { config.SetDir(previousFolder) })
			for _, variable := range []string{"DOCKER_HOST", "DOCKER_CONTEXT", "DOCKER_TLS", "DOCKER_TLS_VERIFY", "DOCKER_CERT_PATH"} {
				t.Setenv(variable, test.environment[variable])
			}
			if test.environment["DOCKER_CERT_PATH"] != "" {
				certificateFolder := filepath.Join(dockerFolder, "certificates")
				t.Setenv("DOCKER_CERT_PATH", certificateFolder)
				for fileName, content := range map[string]string{
					"ca.pem":   "ci ca",
					"cert.pem": "ci cert",
					"key.pem":  "ci key",
				} {
					if !strings.Contains(test.missingFiles, fileName) {
						writeFile(t, filepath.Join(certificateFolder, fileName), content)
					}
				}
			}
			if test.currentContext != "" {
				writeFile(t, filepath.Join(dockerFolder, "config.json"), `{"currentContext":"`+test.currentContext+`"}`)
			}
			createContext(t, "staging", "tcp://staging:2376", "staging ca")
			createContext(t, "production", "ssh://deploy@production", "")

			description := dockerhost.DescribeEndpoint(test.endpoint)
			if description != test.expectedDescription {
				t.Errorf("expected the description %s, got %s", test.expectedDescription, description)
			}

			if runtime.GOOS == "windows" {
				// Docker's default there: localhost may be ::1.
				test.expectedHost = strings.Replace(test.expectedHost, "//localhost:", "//127.0.0.1:", 1)
			}
			resolvedEndpoint, err := dockerhost.ResolveEndpoint(test.endpoint)
			if test.expectedError == "" && err != nil {
				t.Fatal(err)
			}
			if test.expectedError != "" && (err == nil || !strings.HasPrefix(err.Error(), test.expectedError)) {
				t.Fatalf("expected the error %q, got %v", test.expectedError, err)
			}
			if resolvedEndpoint.Host != test.expectedHost {
				t.Errorf("expected the host %q, got %q", test.expectedHost, resolvedEndpoint.Host)
			}
			if string(resolvedEndpoint.CA) != test.expectedCA {
				t.Errorf("expected the CA %q, got %q", test.expectedCA, resolvedEndpoint.CA)
			}
			if resolvedEndpoint.SkipTLSVerify != test.expectedSkipVerify {
				t.Errorf("expected SkipTLSVerify %t, got %t", test.expectedSkipVerify, resolvedEndpoint.SkipTLSVerify)
			}
			if resolvedEndpoint.Context != "" {
				t.Errorf("expected no context, got %q", resolvedEndpoint.Context)
			}
		})
	}
}

// createContext does what docker context create does.
func createContext(t *testing.T, name, host, ca string) {
	t.Helper()
	contextStore := store.New(config.ContextStoreDir(), store.NewConfig(nil))
	err := contextStore.CreateOrUpdate(store.Metadata{
		Name: name,
		Endpoints: map[string]any{
			docker.DockerEndpoint: docker.EndpointMeta{Host: host},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if ca == "" {
		return
	}
	err = contextStore.ResetTLSMaterial(name, &store.ContextTLSData{
		Endpoints: map[string]store.EndpointTLSData{
			docker.DockerEndpoint: {
				Files: map[string][]byte{"ca.pem": []byte(ca)},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestReadAddress(t *testing.T) {
	for _, test := range []struct {
		name        string
		environment string
		endpoint    target.Endpoint
		expected    target.Address
	}{
		{
			name:     "the host of the manifest",
			endpoint: target.Endpoint{Host: "ssh://vm1"},
			expected: target.Address{Host: "ssh://vm1"},
		},
		{
			name:     "the socket of the manifest",
			endpoint: target.Endpoint{Socket: "/run/docker.sock"},
			expected: target.Address{Host: "unix:///run/docker.sock"},
		},
		{
			name:     "the context of the manifest",
			endpoint: target.Endpoint{Context: "prod"},
			expected: target.Address{Context: "prod"},
		},
		{
			name:        "DOCKER_HOST without a scheme",
			environment: "vm1:2375",
			expected:    target.Address{Host: "tcp://vm1:2375"},
		},
		{
			name:        "the default context, which follows DOCKER_HOST",
			environment: "ssh://prod",
			endpoint:    target.Endpoint{Context: "default"},
			expected:    target.Address{Host: "ssh://prod"},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv("DOCKER_CONFIG", t.TempDir())
			t.Setenv("DOCKER_CONTEXT", "")
			t.Setenv("DOCKER_TLS_VERIFY", "")
			t.Setenv("DOCKER_TLS", "")
			t.Setenv("DOCKER_HOST", test.environment)
			address, err := dockerhost.ReadAddress(test.endpoint)
			if err != nil {
				t.Fatal(err)
			}
			if address != test.expected {
				t.Errorf("expected %+v, got %+v", test.expected, address)
			}
		})
	}
}
