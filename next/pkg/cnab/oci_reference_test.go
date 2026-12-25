package cnab_test

import (
	"testing"

	"github.com/opencontainers/go-digest"

	"github.com/sntns/nemo/next/pkg/cnab"
)

const imageDigest = "sha256:5cca9dfa8ba540a32537d586651d3918d6f39761cdf4457fbe32c58c36c1defc"

func TestParseOCIReference(t *testing.T) {
	tests := []struct {
		name              string
		value             string
		expectedString    string
		expectedFullName  string
		expectedRegistry  string
		expectedHasDigest bool
	}{
		{
			name:             "name of Docker Hub",
			value:            "nginx",
			expectedString:   "nginx",
			expectedFullName: "docker.io/library/nginx",
			expectedRegistry: "docker.io",
		},
		{
			name:             "tag",
			value:            "ghcr.io/getporter/examples/porter-hello:v0.2.0",
			expectedString:   "ghcr.io/getporter/examples/porter-hello:v0.2.0",
			expectedFullName: "ghcr.io/getporter/examples/porter-hello:v0.2.0",
			expectedRegistry: "ghcr.io",
		},
		{
			name:              "digest",
			value:             "ghcr.io/getporter/examples/porter-hello@" + imageDigest,
			expectedString:    "ghcr.io/getporter/examples/porter-hello@" + imageDigest,
			expectedFullName:  "ghcr.io/getporter/examples/porter-hello@" + imageDigest,
			expectedRegistry:  "ghcr.io",
			expectedHasDigest: true,
		},
		{
			name:              "tag and digest",
			value:             "carolynvs/whalesayd:v0.1.1@" + imageDigest,
			expectedString:    "carolynvs/whalesayd:v0.1.1@" + imageDigest,
			expectedFullName:  "docker.io/carolynvs/whalesayd:v0.1.1@" + imageDigest,
			expectedRegistry:  "docker.io",
			expectedHasDigest: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			reference, err := cnab.ParseOCIReference(tc.value)
			if err != nil {
				t.Fatal(err)
			}

			if reference.String() != tc.expectedString {
				t.Errorf("String: expected %s, got %s", tc.expectedString, reference)
			}
			if reference.Named.String() != tc.expectedFullName {
				t.Errorf("Named: expected %s, got %s", tc.expectedFullName, reference.Named)
			}
			if reference.Registry() != tc.expectedRegistry {
				t.Errorf("Registry: expected %s, got %s", tc.expectedRegistry, reference.Registry())
			}
			if reference.HasDigest() != tc.expectedHasDigest {
				t.Errorf("HasDigest: expected %v, got %v", tc.expectedHasDigest, reference.HasDigest())
			}
		})
	}

	t.Run("not a name", func(t *testing.T) {
		_, err := cnab.ParseOCIReference("@v1")
		checkErrorContains(t, err, "failed to parse named reference @v1: invalid reference format")
	})

	t.Run("digest of an unknown algorithm", func(t *testing.T) {
		_, err := cnab.ParseOCIReference("nginx@md5:5cca9dfa8ba540a32537d586651d3918")
		checkErrorContains(t, err, "failed to parse named reference nginx@md5:5cca9dfa8ba540a32537d586651d3918: ")
	})
}

func TestOCIReferenceWithDigest(t *testing.T) {
	tests := []struct {
		name           string
		value          string
		digest         digest.Digest
		expectedString string
		expectedError  string
	}{
		{
			name:           "no tag",
			value:          "getporter/porter-hello",
			digest:         imageDigest,
			expectedString: "getporter/porter-hello@" + imageDigest,
		},
		{
			name:           "tag that is kept",
			value:          "getporter/porter-hello:v0.2.0",
			digest:         imageDigest,
			expectedString: "getporter/porter-hello:v0.2.0@" + imageDigest,
		},
		{
			name:          "not a digest",
			value:         "getporter/porter-hello",
			digest:        "oops",
			expectedError: "invalid digest",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			reference, err := cnab.ParseOCIReference(tc.value)
			if err != nil {
				t.Fatal(err)
			}

			digestedReference, err := reference.WithDigest(tc.digest)
			if tc.expectedError != "" {
				checkErrorContains(t, err, tc.expectedError)
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if digestedReference.String() != tc.expectedString {
				t.Errorf("expected %s, got %s", tc.expectedString, digestedReference)
			}
		})
	}
}
