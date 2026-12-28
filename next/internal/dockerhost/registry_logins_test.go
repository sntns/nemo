package dockerhost_test

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"

	"github.com/docker/cli/cli/config"

	"github.com/sntns/nemo/next/internal/dockerhost"
)

func TestReadRegistryLogins(t *testing.T) {
	for name, test := range map[string]struct {
		environmentUser string
		dockerUser      string
		podmanUser      string
		expectedUser    string
	}{
		"the variable, and no file": {
			environmentUser: "ci",
			expectedUser:    "ci",
		},
		"docker login": {
			dockerUser:   "ana",
			expectedUser: "ana",
		},
		"podman login": {
			podmanUser:   "bob",
			expectedUser: "bob",
		},
		"docker login wins over podman login": {
			dockerUser:   "ana",
			podmanUser:   "bob",
			expectedUser: "ana",
		},
		"the variable wins over a file": {
			environmentUser: "ci",
			dockerUser:      "ana",
			expectedUser:    "ci",
		},
		"no login": {},
	} {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			dockerConfigFolder := filepath.Join(home, ".docker")
			podmanFile := filepath.Join(home, "podman.json")
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home) // the home on Windows
			t.Setenv("DOCKER_CONFIG", dockerConfigFolder)
			// The library of docker reads DOCKER_CONFIG once.
			previousFolder := config.Dir()
			config.SetDir(dockerConfigFolder)
			t.Cleanup(func() { config.SetDir(previousFolder) })
			t.Setenv("REGISTRY_AUTH_FILE", podmanFile)
			t.Setenv("DOCKER_AUTH_CONFIG", "")
			if test.environmentUser != "" {
				t.Setenv("DOCKER_AUTH_CONFIG", newLoginFile(test.environmentUser))
			}
			if test.dockerUser != "" {
				writeFile(t, filepath.Join(dockerConfigFolder, "config.json"), newLoginFile(test.dockerUser))
			}
			if test.podmanUser != "" {
				writeFile(t, podmanFile, newLoginFile(test.podmanUser))
			}

			logins, err := dockerhost.ReadRegistryLogins(dockerhost.NewKeychain(), "registry.example.com/shop/api:1.0.0", "nginx:1")
			if err != nil {
				t.Fatal(err)
			}

			expectedHubUser := ""
			if test.expectedUser != "" {
				expectedHubUser = "hub-" + test.expectedUser
			}
			if logins["registry.example.com"].Username != test.expectedUser {
				t.Errorf("expected the login of %q for registry.example.com, got %q", test.expectedUser, logins["registry.example.com"].Username)
			}
			if logins["docker.io"].Username != expectedHubUser {
				t.Errorf("expected the login of %q for docker.io, got %q", expectedHubUser, logins["docker.io"].Username)
			}
		})
	}
}

// newLoginFile returns what docker login writes for a user, and for hub-USER on
// Docker Hub.
func newLoginFile(user string) string {
	registryAuth := base64.StdEncoding.EncodeToString([]byte(user + ":s3cret"))
	hubAuth := base64.StdEncoding.EncodeToString([]byte("hub-" + user + ":s3cret"))
	return `{"auths":{"registry.example.com":{"auth":"` + registryAuth + `"},"https://index.docker.io/v1/":{"auth":"` + hubAuth + `"}}}`
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}
