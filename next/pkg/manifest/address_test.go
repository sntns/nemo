package manifest_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/sntns/nemo/next/pkg/manifest"
)

func TestParseAddress(t *testing.T) {
	digest := "sha256:" + strings.Repeat("a", 64)
	tests := []struct {
		address    string
		repository string
		tag        string
		digest     string
	}{
		{address: "docker://registry.example.com/shop/api:1.4.0", repository: "registry.example.com/shop/api", tag: "1.4.0"},
		{address: "registry.example.com:5000/shop/api:1.4.0", repository: "registry.example.com:5000/shop/api", tag: "1.4.0"},
		{address: "registry.example.com:5000/shop/api", repository: "registry.example.com:5000/shop/api"},
		{address: "registry.example.com/shop/api:1.4.0@" + digest, repository: "registry.example.com/shop/api", tag: "1.4.0", digest: digest},
		{address: "docker://localhost:5000/shop/api", repository: "localhost:5000/shop/api"},
		{address: "docker://localhost:5000/shop/api:1.4.0", repository: "localhost:5000/shop/api", tag: "1.4.0"},
		{address: "localhost:5000/shop/api@" + digest, repository: "localhost:5000/shop/api", digest: digest},
		{address: "docker://localhost:5000/shop/api:1.4.0@" + digest, repository: "localhost:5000/shop/api", tag: "1.4.0", digest: digest},
		{address: "example/db", repository: "docker.io/example/db"},
		{address: "docker://example/db:16", repository: "docker.io/example/db", tag: "16"},
		{address: "docker.io/example/db", repository: "docker.io/example/db"},
		{address: "index.docker.io/example/db", repository: "docker.io/example/db"},
		{address: "db", repository: "docker.io/library/db"},
		{address: "oci:/srv/bundles/api.oci", repository: "oci:" + formatSystemPath(t, "/srv/bundles/api.oci")},
		{address: "oci:/srv/bundles/api.oci:1.4.0", repository: "oci:" + formatSystemPath(t, "/srv/bundles/api.oci"), tag: "1.4.0"},
		{address: "oci:/srv/bundles/../bundles/api.oci:1.4.0@" + digest, repository: "oci:" + formatSystemPath(t, "/srv/bundles/api.oci"), tag: "1.4.0", digest: digest},
		{address: "oci:/srv/shop:old/api.oci:1.4.0@" + digest, repository: "oci:" + formatSystemPath(t, "/srv/shop:old/api.oci"), tag: "1.4.0", digest: digest},
		{address: formatSystemPath(t, "/srv/api/bundle.json"), repository: "oci:" + formatSystemPath(t, "/srv/api/bundle.json")},
	}
	for _, tc := range tests {
		t.Run(tc.address, func(t *testing.T) {
			address, err := manifest.ParseAddress(tc.address)
			if err != nil {
				t.Fatal(err)
			}
			if address.Repository() != tc.repository {
				t.Errorf("expected repository %q, got %q", tc.repository, address.Repository())
			}
			if address.Tag != tc.tag {
				t.Errorf("expected tag %q, got %q", tc.tag, address.Tag)
			}
			if address.Digest != tc.digest {
				t.Errorf("expected digest %q, got %q", tc.digest, address.Digest)
			}
		})
	}
}

func TestParseAddressRelativePath(t *testing.T) {
	digest := "sha256:" + strings.Repeat("a", 64)

	address, err := manifest.ParseAddress("oci:api.oci@" + digest)
	if err != nil {
		t.Fatal(err)
	}

	if address.Tag != "" || address.Digest != digest {
		t.Errorf("expected digest %q and no tag, got %q and %q", digest, address.Digest, address.Tag)
	}
	if !filepath.IsAbs(address.Path) || filepath.Base(address.Path) != "api.oci" {
		t.Errorf("expected the absolute path of api.oci, got %q", address.Path)
	}
}

func TestParseAddressInvalid(t *testing.T) {
	tests := []string{
		"",
		"docker://",
		"oci:",
		"registry.example.com/Shop/api",
		"registry.example.com/shop/api@sha256:abc",
		"https://registry.example.com/shop/api",
	}
	for _, text := range tests {
		t.Run(text, func(t *testing.T) {
			address, err := manifest.ParseAddress(text)
			if err == nil {
				t.Errorf("expected an error, got %+v", address)
			}
		})
	}
}

func TestMakeAddressAbsolute(t *testing.T) {
	tests := []struct {
		address  string
		expected string
	}{
		{address: "oci:bundles/{{.Component}}.oci", expected: "oci:" + formatSystemPath(t, "/srv/shop/bundles/{{.Component}}.oci")},
		{address: "oci:../api.oci:1.4.0", expected: "oci:" + formatSystemPath(t, "/srv/api.oci:1.4.0")},
		{address: "oci:/bundles/api.oci", expected: "oci:" + formatSystemPath(t, "/bundles/api.oci")},
		{address: "api/bundle.json", expected: formatSystemPath(t, "/srv/shop/api/bundle.json")},
		{address: "docker://registry.example.com/shop/api", expected: "docker://registry.example.com/shop/api"},
		{address: "", expected: ""},
	}
	for _, tc := range tests {
		t.Run(tc.address, func(t *testing.T) {
			address := manifest.MakeAddressAbsolute(tc.address, "/srv/shop")
			if address != tc.expected {
				t.Errorf("expected %q, got %q", tc.expected, address)
			}
		})
	}
}
