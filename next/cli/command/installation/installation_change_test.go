package installation

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sntns/nemo/next/pkg/manifest"
)

func TestParseBundleReference(t *testing.T) {
	workingDir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	const (
		repository = "registry.example.com:5000/shop/api"
		digest     = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	)
	tests := []struct {
		name        string
		opts        bundleOptions
		expected    manifest.BundleRef
		expectedErr string
	}{
		{
			name:     "tag",
			opts:     bundleOptions{address: "docker://" + repository + ":1.4.0"},
			expected: manifest.BundleRef{Repository: repository, Version: "1.4.0"},
		},
		{
			name:     "repository and version",
			opts:     bundleOptions{address: "docker://" + repository, version: "1.4.0"},
			expected: manifest.BundleRef{Repository: repository, Version: "1.4.0"},
		},
		{
			name:     "tag and digest",
			opts:     bundleOptions{address: "docker://" + repository + ":1.4.0@" + digest},
			expected: manifest.BundleRef{Repository: repository, Version: "1.4.0", Digest: digest},
		},
		{
			name:     "Docker Hub",
			opts:     bundleOptions{address: "docker://example/db:16"},
			expected: manifest.BundleRef{Repository: "docker.io/example/db", Version: "16"},
		},
		{
			name:     "without docker://",
			opts:     bundleOptions{address: repository + ":1.4.0"},
			expected: manifest.BundleRef{Repository: repository, Version: "1.4.0"},
		},
		{
			name:     "OCI layout",
			opts:     bundleOptions{address: "oci:api.oci"},
			expected: manifest.BundleRef{File: "oci:" + filepath.Join(workingDir, "api.oci")},
		},
		{
			name:     "file",
			opts:     bundleOptions{address: "./bundle.json"},
			expected: manifest.BundleRef{File: filepath.Join(workingDir, "bundle.json")},
		},
		{
			name:        "two versions",
			opts:        bundleOptions{address: "docker://" + repository + ":1.4.0", version: "1.5.0"},
			expectedErr: "--version cannot be used with --bundle",
		},
		{
			name:        "empty tag",
			opts:        bundleOptions{address: "docker://" + repository + ":"},
			expectedErr: "invalid reference format",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			bundle, err := tc.opts.ParseReference()
			if tc.expectedErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.expectedErr) {
					t.Fatalf("expected error %q, got %v", tc.expectedErr, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if bundle != tc.expected {
				t.Errorf("expected %+v, got %+v", tc.expected, bundle)
			}
		})
	}
}
