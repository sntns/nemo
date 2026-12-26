package load_test

import (
	"errors"
	"fmt"
	"maps"
	"strings"
	"testing"

	"github.com/sntns/nemo/next/internal/load"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/manifest"
)

// newDependentBundle returns the bundle of api, which requires this dependency as
// db.
func newDependentBundle(t *testing.T, dependencyJSON string) load.RenderedBundle {
	t.Helper()
	bundleJSON := fmt.Sprintf(`{
		"schemaVersion": "1.2.0", "name": "api", "version": "1.4.0",
		"invocationImages": [{"imageType": "docker", "image": "%s"}],
		"custom": {"io.cnab.dependencies": {"requires": {"db": %s}}}
	}`, apiImage, dependencyJSON)
	bundle, err := load.DecodeBundle(apiAddress, apiRepository, "sha256:aa", []byte(bundleJSON))
	if err != nil {
		t.Fatal(err)
	}
	return load.RenderedBundle{Bundle: bundle}
}

func TestBindDependencies(t *testing.T) {
	const databaseRepository = "registry.example.com/shop/database"
	newInstallation := func(name, repository string) manifest.Installation {
		return manifest.Installation{
			Name:   name,
			Bundle: manifest.BundleRef{Repository: repository, Version: "16.2.0"},
		}
	}
	newExternalInstallation := func(name, repository string) manifest.Installation {
		return manifest.Installation{
			Name:     name,
			External: &manifest.External{Repository: repository},
		}
	}

	tests := []struct {
		name string
		// requiredBundle is databaseRepository if it is empty.
		requiredBundle string
		installations  []manifest.Installation
		// dependencies are those that the manifest gives api.
		dependencies  map[string]string
		expectedName  string
		expectedError string
		hasRemedy     bool
	}{
		{
			name:          "the one installation of the required repository, whatever its name",
			installations: []manifest.Installation{newInstallation("postgres", databaseRepository)},
			expectedName:  "postgres",
		},
		{
			name:           "a repository of Docker Hub, by its short name",
			requiredBundle: "example/db:16",
			installations:  []manifest.Installation{newInstallation("postgres", "docker.io/example/db")},
			expectedName:   "postgres",
		},
		{
			name:           "a repository of Docker Hub, by its whole name",
			requiredBundle: "docker.io/example/db",
			installations:  []manifest.Installation{newInstallation("postgres", "example/db")},
			expectedName:   "postgres",
		},
		{
			name:           "a required bundle with its scheme and its digest",
			requiredBundle: "docker://" + databaseRepository + "@sha256:" + strings.Repeat("a", 64),
			installations:  []manifest.Installation{newInstallation("postgres", databaseRepository)},
			expectedName:   "postgres",
		},
		{
			name: "the manifest wins over the repository",
			installations: []manifest.Installation{
				newInstallation("postgres", databaseRepository),
				newInstallation("replica", databaseRepository),
			},
			dependencies: map[string]string{"db": "replica"},
			expectedName: "replica",
		},
		{
			name:          "an external installation, by the repository that it declares",
			installations: []manifest.Installation{newExternalInstallation("managed", databaseRepository)},
			expectedName:  "managed",
		},
		{
			name:           "an external installation of Docker Hub",
			requiredBundle: "docker.io/example/db",
			installations:  []manifest.Installation{newExternalInstallation("managed", "example/db")},
			expectedName:   "managed",
		},
		{
			name: "an external installation of another repository",
			installations: []manifest.Installation{
				newInstallation("postgres", databaseRepository),
				newExternalInstallation("cache", "registry.example.com/shop/cache"),
			},
			expectedName: "postgres",
		},
		{
			name:          "the installation that has the name of the repository",
			installations: []manifest.Installation{newExternalInstallation("database", "")},
			expectedName:  "database",
		},
		{
			name: "two installations of the repository",
			installations: []manifest.Installation{
				newInstallation("postgres", databaseRepository),
				newInstallation("replica", databaseRepository),
			},
			expectedError: "api: dependency db is provided by several installations: postgres, replica",
			hasRemedy:     true,
		},
		{
			name:          "no installation",
			installations: []manifest.Installation{newInstallation("cache", "registry.example.com/shop/cache")},
			expectedError: "api: dependency db (registry.example.com/shop/database) is not provided by any installation of the stack",
			hasRemedy:     true,
		},
		{
			name:          "a dependency that the bundle does not require",
			installations: []manifest.Installation{newInstallation("postgres", databaseRepository)},
			dependencies:  map[string]string{"dbs": "postgres"},
			expectedError: "api: dependency dbs is not declared by bundle registry.example.com/shop/api:1.4.0\n  Did you mean db?",
		},
		{
			name:           "a required bundle that is no address",
			requiredBundle: "Shop/Database",
			expectedError:  "api: dependency db: Shop/Database: invalid reference format",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			requiredBundle := tc.requiredBundle
			if requiredBundle == "" {
				requiredBundle = databaseRepository
			}
			api := manifest.Installation{
				Name:         "api",
				Bundle:       manifest.BundleRef{Repository: apiRepository, Version: "1.4.0"},
				Dependencies: tc.dependencies,
			}
			stackManifest := &manifest.Manifest{Installations: append(tc.installations, api)}
			bundles := map[string]load.RenderedBundle{
				"api": newDependentBundle(t, `{"bundle": "`+requiredBundle+`"}`),
			}

			boundDependencies, problems := load.BindDependencies(stackManifest, bundles)

			if tc.expectedError == "" {
				expectedDependencies := map[string]string{"db": tc.expectedName}
				if len(problems) > 0 || !maps.Equal(boundDependencies["api"], expectedDependencies) {
					t.Fatalf("expected %v, got %v and %v", expectedDependencies, boundDependencies["api"], problems)
				}
				return
			}
			if len(problems) != 1 || !errors.Is(problems, errdefs.ErrInvalid) || !strings.HasPrefix(problems.Error(), tc.expectedError) {
				t.Fatalf("expected the error %q alone, got %v", tc.expectedError, problems)
			}
			if hasRemedy := problems[0].Remedy.Code == errdefs.RemedyBindDependency; hasRemedy != tc.hasRemedy {
				t.Errorf("expected a remedy: %t, got %+v", tc.hasRemedy, problems[0].Remedy)
			}
			if boundDependencies["api"] != nil {
				t.Errorf("expected no dependency, got %v", boundDependencies["api"])
			}
		})
	}
}
