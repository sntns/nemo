package load_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/sntns/nemo/next/internal/load"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/manifest"
)

// A bundle that cannot be read is a problem, and is not left out: an up of the whole
// stack would uninstall it.
func TestLoadManifestBundles(t *testing.T) {
	tests := []struct {
		name          string
		bundle        manifest.BundleRef
		registry      *fakeRegistry
		expectedPull  string
		expectedError string
		expectedKind  error
	}{
		{
			name:         "the digest of the manifest",
			bundle:       manifest.BundleRef{Version: "1.4.0", Digest: "sha256:aa"},
			registry:     &fakeRegistry{digest: "sha256:aa"},
			expectedPull: apiAddress + " sha256:aa",
		},
		{
			name:          "another digest",
			bundle:        manifest.BundleRef{Version: "1.4.0", Digest: "sha256:aa"},
			registry:      &fakeRegistry{digest: "sha256:bb"},
			expectedError: "sha256:bb",
			expectedKind:  errdefs.ErrIntegrity,
		},
		{
			name:          "another version",
			bundle:        manifest.BundleRef{Version: "1.5.0"},
			registry:      &fakeRegistry{digest: "sha256:aa"},
			expectedError: "has version 1.4.0, but version 1.5.0 is required",
			expectedKind:  errdefs.ErrConflict,
		},
		{
			name:         "a tag with a v",
			bundle:       manifest.BundleRef{Version: "v1.4.0", Digest: "sha256:aa"},
			registry:     &fakeRegistry{digest: "sha256:aa"},
			expectedPull: "docker://" + apiRepository + ":v1.4.0 sha256:aa",
		},
		{
			name:          "a bundle that cannot be read",
			bundle:        manifest.BundleRef{Version: "1.4.0", Digest: "sha256:aa"},
			registry:      &fakeRegistry{digest: "sha256:aa", err: errdefs.ErrNotFound},
			expectedError: "api: ",
			expectedKind:  errdefs.ErrNotFound,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			loader := newLoader(tc.registry, manifest.Installation{Name: "api", Bundle: tc.bundle})

			manifestBundles := loader.LoadManifestBundles(t.Context(), nil)

			if tc.expectedError == "" {
				if len(manifestBundles.Problems) > 0 || len(manifestBundles.Installations) != 1 {
					t.Errorf("expected one installation, got %+v and %v", manifestBundles.Installations, manifestBundles.Problems)
				}
				if !slices.Equal(tc.registry.pulls, []string{tc.expectedPull}) {
					t.Errorf("expected the pull %s, got %v", tc.expectedPull, tc.registry.pulls)
				}
				return
			}
			if len(manifestBundles.Bundles) > 0 {
				t.Errorf("expected no bundle, got %v", manifestBundles.Bundles)
			}
			if !errors.Is(manifestBundles.Problems, tc.expectedKind) || !strings.Contains(manifestBundles.Problems.Error(), tc.expectedError) {
				t.Errorf("expected the error %q, got %v", tc.expectedError, manifestBundles.Problems)
			}
		})
	}
}

// The bundles of the other installations are not read: their registry may be out of
// reach.
func TestLoadManifestBundlesOfNamedInstallations(t *testing.T) {
	registry := &fakeRegistry{digest: "sha256:aa"}
	loader := newLoader(registry,
		manifest.Installation{Name: "api", Bundle: manifest.BundleRef{Version: "1.4.0"}},
		manifest.Installation{Name: "web", Bundle: manifest.BundleRef{Version: "1.4.0"}},
	)

	manifestBundles := loader.LoadManifestBundles(t.Context(), []string{"api"})

	if len(manifestBundles.Problems) > 0 || len(manifestBundles.Bundles) != 1 {
		t.Errorf("expected one bundle, got %v and %v", manifestBundles.Bundles, manifestBundles.Problems)
	}
	if !slices.Equal(registry.pulls, []string{apiAddress}) {
		t.Errorf("expected the pull of api alone, got %v", registry.pulls)
	}
}

// A tag may have moved since the plan was made: the digests of the plan are read.
func TestLoadManifestBundlesOfPlan(t *testing.T) {
	tests := []struct {
		name           string
		manifestDigest string
		expectedDigest string
	}{
		{
			name:           "the digest of the plan",
			expectedDigest: "sha256:planned",
		},
		{
			name:           "the digest of the manifest wins",
			manifestDigest: "sha256:aa",
			expectedDigest: "sha256:aa",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			registry := &fakeRegistry{digest: tc.expectedDigest}
			loader := newLoader(registry, manifest.Installation{
				Name:   "api",
				Bundle: manifest.BundleRef{Version: "1.4.0", Digest: tc.manifestDigest},
			})
			loader.Digests = map[string]string{"api": "sha256:planned"}

			manifestBundles := loader.LoadManifestBundles(t.Context(), nil)

			if len(manifestBundles.Problems) > 0 {
				t.Fatal(manifestBundles.Problems)
			}
			expectedPulls := []string{apiAddress + " " + tc.expectedDigest}
			if !slices.Equal(registry.pulls, expectedPulls) {
				t.Errorf("expected the pulls %v, got %v", expectedPulls, registry.pulls)
			}
		})
	}
}

// unresolvedRenderer finds a network whose name has a variable without a value.
type unresolvedRenderer struct{}

func (unresolvedRenderer) Render(load.RenderRequest) (load.BundleResources, error) {
	return load.BundleResources{UnresolvedVariables: []string{"NETWORK_NAME"}}, nil
}

func TestLoadManifestBundlesUnresolvedVariable(t *testing.T) {
	loader := newLoader(&fakeRegistry{digest: "sha256:aa"}, manifest.Installation{
		Name:   "api",
		Bundle: manifest.BundleRef{Version: "1.4.0"},
	})
	loader.Renderer = unresolvedRenderer{}

	manifestBundles := loader.LoadManifestBundles(t.Context(), nil)

	const expectedProblem = "api: variable NETWORK_NAME is used in the name, the driver or the options of a network or a volume of the stack: write the value of its parameter as text in the manifest, not with a source such as {env: NAME} or {path: FILE}"
	if manifestBundles.Problems.Error() != expectedProblem {
		t.Errorf("expected the problem %q, got %q", expectedProblem, manifestBundles.Problems)
	}
}
